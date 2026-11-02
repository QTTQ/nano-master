# 网络传输治理

Nano 的 `transport` 只负责承载连接，不负责账号、战斗或业务数据。当前主路径统一使用 `NewManagedWebSocketHandler`，不保留旧的裸 WebSocket 入口，避免业务绕过连接治理。

## 推荐配置

```go
metrics := transport.NewMetricsCollector()

handler := transport.NewManagedWebSocketHandler(transport.WebSocketConfig{
	MaxConnections:          256,
	MaxConnectionsPerIP:     32,
	MessagesPerSecond:       60,
	MessageBurst:            30,
	IPMessagesPerSecond:     180,
	IPMessageBurst:          90,
	AccountMessagesPerSecond: 90,
	AccountMessageBurst:      45,
	RateLimitKeyCapacity:     4096,
	MaxMessageBytes:         32 * 1024,
	OutboundQueueSize:       64,
	WriteTimeout:             2 * time.Second,
	SlowClientTimeout:        500 * time.Millisecond,
	IdleTimeout:              20 * time.Second,
	CircuitBreaker:           transport.NewCircuitBreaker(5, 5*time.Second),
	Admission: func(request *http.Request) error {
		// 这里可以做快速票据、来源地址或维护模式检查。
		return nil
	},
	OriginPatterns: []string{"game.example.com"},
	Metrics:                  metrics,
}, func(ctx context.Context, conn *transport.ManagedWebSocketConn) {
		// 只通过 conn.Read / conn.Send 路由游戏协议。
})
```

策略含义：

- `MaxConnections`：整个 WebSocket 服务的活动连接上限。
- `MaxConnectionsPerIP`：单个来源地址的连接上限；默认不信任客户端伪造的 `X-Forwarded-For`。
- `MessagesPerSecond`：单连接消息速率。
- `IPMessagesPerSecond`：同一来源地址共享的消息速率；为 0 时跟随 `MessagesPerSecond`。
- `AccountMessagesPerSecond`：调用登录成功后 `conn.SetRateKey(playerID)`，对同一账号的多个连接共享限流桶。
- `RateLimitKeyCapacity`：限制 IP/账号限流桶数量，默认 4096；达到上限时淘汰最久未使用的 key，避免伪造身份造成无界内存增长。
- `OutboundQueueSize`：每连接有界出站队列；队列满后会等待 `SlowClientTimeout`，仍无法消费就关闭慢连接。
- `WriteTimeout`：每条出站消息的独立写超时。
- `CircuitBreaker`：连续写失败达到阈值后暂时拒绝新的连接，超时后允许一次探测。
- `Admission`：升级 WebSocket 前的自定义准入回调；可用于快速票据、IP 黑名单或维护模式检查。
- `OriginPatterns`：允许浏览器跨域 WebSocket 的来源主机模式；默认只允许同源，生产环境应填写明确域名。
- `IdleTimeout`：服务端连续收不到任何入站消息时剔除连接；Godot/Cocos SDK 的应用层心跳会刷新这个计时。

业务路由中的登录处理应在身份确认后设置账号限流键：

```go
conn.SetRateKey(identity.PlayerID)
```

`Admission` 只适合快速、无副作用的请求检查。账号登录、存档恢复和角色创建仍应在握手完成后由游戏会话处理，避免把网络准入路径变成慢数据库路径。

断路器是进程级保护开关，不是业务服务的远程调用熔断器；建议只在明确需要快速止损时启用，并把阈值设置得高于单个慢客户端可能造成的失败数量。

业务会话统一通过 `conn.Read` 和 `conn.Send` 访问网络；不要在游戏会话中直接持有底层 `websocket.Conn`。

## 指标与外部监控

内置指标收集器不会依赖 Prometheus 或 OpenTelemetry：

```go
metrics := transport.NewMetricsCollector()
metrics.Inc("game_login_total")

metricsHandler := transport.PrometheusHandler(metrics)
http.Handle("/metrics", metricsHandler)
```

也可以实现 `transport.MetricsSink` 接到 OpenTelemetry、StatsD 或现有监控系统：

```go
type otelSink struct{}

func (otelSink) RecordMetric(name string, value float64, kind transport.MetricKind) {
	// 把 name/value/kind 转成项目已有的 Counter、Gauge 或 Histogram。
}

metrics := transport.NewMetricsCollector(otelSink{})
```

指标接收器运行在网络调用路径上，适配外部 SDK 时应保持非阻塞；需要批量或异步上报时，在适配器内部自行排队，不能让监控故障反向阻塞游戏收发包。

## Admin 管理端点

`transport.NewAdminHandler` 聚合健康检查、指标和调试信息：

```go
admin := transport.NewAdminHandler(transport.AdminConfig{
    MetricsCollector: metrics,
    Version:          "0.7.0",
    StartTime:        time.Now(),
    SceneStats: func() []transport.SceneStat {
        // 返回当前场景统计信息
        return []transport.SceneStat{{ID: "field", ActorCount: 42}}
    },
})

mux := http.NewServeMux()
mux.Handle("/health", admin)
mux.Handle("/metrics", admin)
mux.Handle("/debug", admin)
```

端点：

- `/health`：健康检查，返回 `{"status":"ok","version":"0.7.0","uptime":...}`。
- `/metrics`：Prometheus 文本格式指标，由 `MetricsCollector` 提供。
- `/debug`：JSON 调试信息，包含版本、运行时长、场景统计和指标快照。

## Docker 部署

使用根目录 `Dockerfile` 构建生产镜像：

```bash
docker build -t nano-game-server .
docker run -p 8080:8080 nano-game-server ./examples/demo/godot/server
```

多阶段构建，alpine 基础镜像，产物体积约 20MB。

常用网络指标包括：

- `transport_active_connections`
- `transport_connections_accepted_total`
- `transport_connections_closed_total`
- `transport_connections_rejected_total`
- `transport_admission_rejected_total`
- `transport_messages_received_total`
- `transport_messages_sent_total`
- `transport_messages_rejected_total`
- `transport_rate_limited_total`
- `transport_bytes_received_total`
- `transport_bytes_sent_total`
- `transport_read_errors_total`
- `transport_write_errors_total`
- `transport_read_latency_seconds`
- `transport_write_latency_seconds`
- `transport_write_timeout_total`
- `transport_outbound_dropped_total`
- `transport_slow_clients_closed_total`
- `transport_circuit_open_rejected_total`
- `transport_idle_timeout_total`

延迟使用 histogram 的 count/sum/max 导出；带宽直接使用收发字节累计值；错误率由 `transport_read_errors_total`、`transport_write_errors_total` 除以对应收发消息计数按监控窗口计算，避免在框架内固定业务窗口或标签维度。

## 连接治理的边界

这套能力解决的是单个游戏进程的连接保护和可观测性，不替代云负载均衡、WAF、DDoS 防护或跨进程服务熔断。正式部署时仍应在进程前面配置 TLS、反向代理、连接超时和 IP 黑名单策略。浏览器跨域连接不要使用全开放来源，优先把前端域名写入 `OriginPatterns`。
