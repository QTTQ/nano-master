package transport

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

var (
	// ErrConnectionLimit 表示当前连接数已达到服务配置上限。
	ErrConnectionLimit = errors.New("websocket connection limit reached")
	// ErrIPConnectionLimit 表示当前来源地址的连接数已达到上限。
	ErrIPConnectionLimit = errors.New("websocket ip connection limit reached")
	// ErrCircuitOpen 表示传输断路器暂时拒绝新的连接。
	ErrCircuitOpen = errors.New("websocket circuit breaker is open")
	// ErrMessageRateLimited 表示消息超过了连接、来源地址或账号限流。
	ErrMessageRateLimited = errors.New("websocket message rate limited")
	// ErrOutboundQueueFull 表示客户端出站队列已满，被判定为慢连接。
	ErrOutboundQueueFull = errors.New("websocket outbound queue is full")
)

// MetricKind 表示传输指标的聚合类型。
type MetricKind string

const (
	// MetricCounter 表示只增不减的累计指标。
	MetricCounter MetricKind = "counter"
	// MetricGauge 表示当前值指标。
	MetricGauge MetricKind = "gauge"
	// MetricHistogram 表示延迟或大小等观测值。
	MetricHistogram MetricKind = "histogram"
)

// MetricsSink 是传输层向外部监控系统暴露的最小指标接口。
// 业务可以把它适配到 Prometheus、OpenTelemetry 或自己的监控 SDK。
type MetricsSink interface {
	RecordMetric(name string, value float64, kind MetricKind)
}

// MetricsSinkFunc 让普通函数可以直接作为指标接收器。
type MetricsSinkFunc func(name string, value float64, kind MetricKind)

// RecordMetric 调用函数式指标接收器。
func (f MetricsSinkFunc) RecordMetric(name string, value float64, kind MetricKind) {
	if f != nil {
		f(name, value, kind)
	}
}

// HistogramSnapshot 是一项延迟或大小观测的聚合结果。
type HistogramSnapshot struct {
	Count uint64  `json:"count"`
	Sum   float64 `json:"sum"`
	Max   float64 `json:"max"`
}

// MetricsSnapshot 是传输层当前指标的可序列化快照。
type MetricsSnapshot struct {
	Counters   map[string]uint64            `json:"counters"`
	Gauges     map[string]int64             `json:"gauges"`
	Histograms map[string]HistogramSnapshot `json:"histograms"`
}

// PrometheusHandler 返回一个可挂到任意 HTTP 路由的 Prometheus 指标处理器。
// 它不创建独立 HTTP 服务，避免传输层为了监控反向侵入游戏入口。
func PrometheusHandler(metrics *MetricsCollector) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		if metrics == nil {
			return
		}
		_, _ = writer.Write([]byte(metrics.PrometheusText()))
	})
}

type histogramValue struct {
	count uint64
	sum   float64
	max   float64
}

// MetricsCollector 是一个无依赖的内存指标收集器。
// 它适合本地开发和测试，也可以通过 PrometheusText 导出给 Prometheus 抓取。
type MetricsCollector struct {
	mu         sync.RWMutex
	counters   map[string]uint64
	gauges     map[string]int64
	histograms map[string]histogramValue
	sinks      []MetricsSink
}

// NewMetricsCollector 创建一个指标收集器，并可选地挂接外部指标接收器。
func NewMetricsCollector(sinks ...MetricsSink) *MetricsCollector {
	filtered := make([]MetricsSink, 0, len(sinks))
	for _, sink := range sinks {
		if sink != nil {
			filtered = append(filtered, sink)
		}
	}
	return &MetricsCollector{
		counters:   map[string]uint64{},
		gauges:     map[string]int64{},
		histograms: map[string]histogramValue{},
		sinks:      filtered,
	}
}

// Inc 增加一个累计指标。
func (m *MetricsCollector) Inc(name string) { m.Add(name, 1) }

// RecordMetric 让收集器自身也满足 MetricsSink，便于直接放入 WebSocketConfig。
func (m *MetricsCollector) RecordMetric(name string, value float64, kind MetricKind) {
	switch kind {
	case MetricCounter:
		if value > 0 {
			m.Add(name, uint64(value))
		}
	case MetricGauge:
		m.SetGauge(name, int64(value))
	case MetricHistogram:
		m.Observe(name, value)
	}
}

// Add 增加一个累计指标。
func (m *MetricsCollector) Add(name string, value uint64) {
	if m == nil || name == "" || value == 0 {
		return
	}
	m.mu.Lock()
	m.counters[name] += value
	m.mu.Unlock()
	m.emit(name, float64(value), MetricCounter)
}

// SetGauge 设置一个当前值指标。
func (m *MetricsCollector) SetGauge(name string, value int64) {
	if m == nil || name == "" {
		return
	}
	m.mu.Lock()
	m.gauges[name] = value
	m.mu.Unlock()
	m.emit(name, float64(value), MetricGauge)
}

// Observe 记录一项观测值。
func (m *MetricsCollector) Observe(name string, value float64) {
	if m == nil || name == "" {
		return
	}
	m.mu.Lock()
	histogram := m.histograms[name]
	histogram.count++
	histogram.sum += value
	if histogram.count == 1 || value > histogram.max {
		histogram.max = value
	}
	m.histograms[name] = histogram
	m.mu.Unlock()
	m.emit(name, value, MetricHistogram)
}

// Snapshot 返回一份不会被后续采样修改的指标快照。
func (m *MetricsCollector) Snapshot() MetricsSnapshot {
	if m == nil {
		return MetricsSnapshot{Counters: map[string]uint64{}, Gauges: map[string]int64{}, Histograms: map[string]HistogramSnapshot{}}
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	snapshot := MetricsSnapshot{
		Counters:   make(map[string]uint64, len(m.counters)),
		Gauges:     make(map[string]int64, len(m.gauges)),
		Histograms: make(map[string]HistogramSnapshot, len(m.histograms)),
	}
	for name, value := range m.counters {
		snapshot.Counters[name] = value
	}
	for name, value := range m.gauges {
		snapshot.Gauges[name] = value
	}
	for name, value := range m.histograms {
		snapshot.Histograms[name] = HistogramSnapshot{Count: value.count, Sum: value.sum, Max: value.max}
	}
	return snapshot
}

// PrometheusText 返回无标签 Prometheus exposition 文本。
// 需要标签时可直接实现 MetricsSink，把指标转接到业务监控 SDK。
func (m *MetricsCollector) PrometheusText() string {
	snapshot := m.Snapshot()
	var builder strings.Builder
	counterNames := sortedKeys(snapshot.Counters)
	for _, name := range counterNames {
		fmt.Fprintf(&builder, "%s %d\n", name, snapshot.Counters[name])
	}
	gaugeNames := sortedGaugeKeys(snapshot.Gauges)
	for _, name := range gaugeNames {
		fmt.Fprintf(&builder, "%s %d\n", name, snapshot.Gauges[name])
	}
	histogramNames := sortedHistogramKeys(snapshot.Histograms)
	for _, name := range histogramNames {
		value := snapshot.Histograms[name]
		fmt.Fprintf(&builder, "%s_count %d\n%s_sum %g\n%s_max %g\n", name, value.Count, name, value.Sum, name, value.Max)
	}
	return builder.String()
}

func (m *MetricsCollector) emit(name string, value float64, kind MetricKind) {
	m.mu.RLock()
	sinks := append([]MetricsSink(nil), m.sinks...)
	m.mu.RUnlock()
	for _, sink := range sinks {
		sink.RecordMetric(name, value, kind)
	}
}

func sortedKeys(values map[string]uint64) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func sortedGaugeKeys(values map[string]int64) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func sortedHistogramKeys(values map[string]HistogramSnapshot) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// CircuitBreaker 是一个轻量连接准入断路器。
// 连续写入失败达到阈值后暂时拒绝新连接，等待 resetTimeout 后允许一次探测。
type CircuitBreaker struct {
	mu               sync.Mutex
	failureThreshold int
	resetTimeout     time.Duration
	failures         int
	openedAt         time.Time
	halfOpen         bool
}

// NewCircuitBreaker 创建一个断路器。
func NewCircuitBreaker(failureThreshold int, resetTimeout time.Duration) *CircuitBreaker {
	if failureThreshold <= 0 {
		failureThreshold = 5
	}
	if resetTimeout <= 0 {
		resetTimeout = 5 * time.Second
	}
	return &CircuitBreaker{failureThreshold: failureThreshold, resetTimeout: resetTimeout}
}

// Allow 判断当前请求是否可以通过断路器。
func (b *CircuitBreaker) Allow() bool {
	allowed, _ := b.allow()
	return allowed
}

// allow 判断连接是否可以通过断路器，并返回本次是否占用了半开探测位。
// 半开探测位必须在连接结束时收口，否则一个没有发送消息的探测连接会永久卡住断路器。
func (b *CircuitBreaker) allow() (allowed bool, probe bool) {
	if b == nil {
		return true, false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.openedAt.IsZero() {
		return true, false
	}
	if time.Since(b.openedAt) < b.resetTimeout {
		return false, false
	}
	if b.halfOpen {
		return false, false
	}
	b.halfOpen = true
	return true, true
}

// Success 记录一次成功操作并关闭断路器。
func (b *CircuitBreaker) Success() {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.failures = 0
	b.openedAt = time.Time{}
	b.halfOpen = false
	b.mu.Unlock()
}

// Failure 记录一次失败操作，必要时打开断路器。
func (b *CircuitBreaker) Failure() {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.halfOpen {
		b.openedAt = time.Now()
		b.halfOpen = false
		return
	}
	b.failures++
	if b.failures >= b.failureThreshold {
		b.openedAt = time.Now()
	}
}

type tokenBucket struct {
	mu       sync.Mutex
	rate     float64
	burst    float64
	tokens   float64
	lastSeen time.Time
}

func newTokenBucket(rate float64, burst int) *tokenBucket {
	if rate <= 0 {
		return nil
	}
	if burst <= 0 {
		burst = 1
	}
	now := time.Now()
	return &tokenBucket{rate: rate, burst: float64(burst), tokens: float64(burst), lastSeen: now}
}

func (b *tokenBucket) allow() bool {
	if b == nil {
		return true
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	if elapsed := now.Sub(b.lastSeen).Seconds(); elapsed > 0 {
		b.tokens += elapsed * b.rate
		if b.tokens > b.burst {
			b.tokens = b.burst
		}
	}
	b.lastSeen = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

type keyedLimiter struct {
	mu      sync.Mutex
	rate    float64
	burst   int
	maxKeys int
	bucket  map[string]*tokenBucket
}

func newKeyedLimiter(rate float64, burst, maxKeys int) *keyedLimiter {
	if rate <= 0 {
		return nil
	}
	if maxKeys <= 0 {
		maxKeys = 4096
	}
	return &keyedLimiter{rate: rate, burst: burst, maxKeys: maxKeys, bucket: map[string]*tokenBucket{}}
}

func (l *keyedLimiter) allow(key string) bool {
	if l == nil || key == "" {
		return true
	}
	return l.bucketFor(key).allow()
}

func (l *keyedLimiter) bucketFor(key string) *tokenBucket {
	l.mu.Lock()
	defer l.mu.Unlock()
	bucket := l.bucket[key]
	if bucket == nil {
		if len(l.bucket) >= l.maxKeys {
			l.evictOldestLocked()
		}
		bucket = newTokenBucket(l.rate, l.burst)
		l.bucket[key] = bucket
	}
	return bucket
}

func (l *keyedLimiter) evictOldestLocked() {
	oldestKey := ""
	var oldest time.Time
	for key, bucket := range l.bucket {
		seen := bucket.lastActivity()
		if oldestKey == "" || seen.Before(oldest) {
			oldestKey = key
			oldest = seen
		}
	}
	if oldestKey != "" {
		delete(l.bucket, oldestKey)
	}
}

func (b *tokenBucket) lastActivity() time.Time {
	if b == nil {
		return time.Time{}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.lastSeen
}

// WebSocketConfig 定义托管 WebSocket 会话的治理策略。
// 零值保持轻量默认行为；设置上限后会自动启用连接准入、消息限流和出站背压。
type WebSocketConfig struct {
	// MaxConnections 为全局最大活动连接数，0 表示不限制。
	MaxConnections int
	// MaxConnectionsPerIP 为单个来源地址最大连接数，0 表示不限制。
	MaxConnectionsPerIP int
	// MessagesPerSecond 为每连接消息速率，0 表示不限制。
	MessagesPerSecond float64
	// MessageBurst 为每连接限流桶的初始突发容量。
	MessageBurst int
	// IPMessagesPerSecond 为同一来源地址共享的消息速率，0 跟随 MessagesPerSecond。
	IPMessagesPerSecond float64
	// IPMessageBurst 为来源地址限流桶的初始突发容量，0 跟随 MessageBurst。
	IPMessageBurst int
	// AccountMessagesPerSecond 为同一账号或玩家身份共享的消息速率。
	AccountMessagesPerSecond float64
	// AccountMessageBurst 为账号限流桶的初始突发容量。
	AccountMessageBurst int
	// RateLimitKeyCapacity 限制 IP 和账号限流桶的总数量，0 使用 4096，防止伪造 key 造成无界内存增长。
	RateLimitKeyCapacity int
	// MaxMessageBytes 限制单条入站消息大小，0 使用 32 KiB 默认值。
	MaxMessageBytes int64
	// OutboundQueueSize 为每连接出站队列容量，0 使用 64 条默认值。
	OutboundQueueSize int
	// WriteTimeout 为单条消息写入超时时间，0 使用 5 秒默认值。
	WriteTimeout time.Duration
	// SlowClientTimeout 为出站队列满时等待消费者的时间，0 表示立即剔除。
	SlowClientTimeout time.Duration
	// IdleTimeout 为连接无任何入站消息时的最大空闲时间，0 表示关闭空闲剔除。
	// 推荐与 Godot/Cocos SDK 的应用层心跳周期配合使用。
	IdleTimeout time.Duration
	// CircuitBreaker 可选；连续写入失败时暂时拒绝新连接。
	CircuitBreaker *CircuitBreaker
	// Admission 在 WebSocket 升级前执行自定义连接准入检查。
	// 可用于接入登录票据、IP 黑名单、维护模式等轻量策略；返回错误即拒绝升级。
	Admission ConnectionAdmission
	// OriginPatterns 是允许浏览器跨域连接的来源主机模式。
	// 默认只允许请求自身来源；跨域部署时应填写明确主机，不要用通配符放开所有来源。
	OriginPatterns []string
	// Metrics 可选；未设置时不产生外部指标，但不会影响协议运行。
	Metrics MetricsSink
}

// ConnectionAdmission 是升级 WebSocket 前执行的连接准入策略。
// 它只负责快速拒绝请求，不应在这里执行耗时的账号登录或数据库操作。
type ConnectionAdmission func(*http.Request) error

func (c WebSocketConfig) normalize() WebSocketConfig {
	if c.MaxMessageBytes == 0 {
		c.MaxMessageBytes = 32 * 1024
	}
	if c.MaxMessageBytes < 0 {
		c.MaxMessageBytes = -1
	}
	if c.OutboundQueueSize <= 0 {
		c.OutboundQueueSize = 64
	}
	if c.WriteTimeout <= 0 {
		c.WriteTimeout = 5 * time.Second
	}
	if c.MessageBurst <= 0 && c.MessagesPerSecond > 0 {
		c.MessageBurst = 1
	}
	if c.AccountMessageBurst <= 0 && c.AccountMessagesPerSecond > 0 {
		c.AccountMessageBurst = 1
	}
	if c.IPMessagesPerSecond <= 0 {
		c.IPMessagesPerSecond = c.MessagesPerSecond
	}
	if c.IPMessageBurst <= 0 && c.IPMessagesPerSecond > 0 {
		c.IPMessageBurst = c.MessageBurst
	}
	if c.RateLimitKeyCapacity <= 0 {
		c.RateLimitKeyCapacity = 4096
	}
	if c.OriginPatterns != nil {
		c.OriginPatterns = append([]string(nil), c.OriginPatterns...)
	}
	return c
}

type connectionAdmission struct {
	mu          sync.Mutex
	max         int
	maxPerIP    int
	total       int
	byIP        map[string]int
	metrics     MetricsSink
	activeGauge atomic.Int64
}

func newConnectionAdmission(config WebSocketConfig) *connectionAdmission {
	return &connectionAdmission{max: config.MaxConnections, maxPerIP: config.MaxConnectionsPerIP, byIP: map[string]int{}, metrics: config.Metrics}
}

func (a *connectionAdmission) acquire(ip string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.max > 0 && a.total >= a.max {
		metricInc(a.metrics, "transport_connections_rejected_total")
		metricInc(a.metrics, "transport_connection_limit_rejected_total")
		return ErrConnectionLimit
	}
	if a.maxPerIP > 0 && a.byIP[ip] >= a.maxPerIP {
		metricInc(a.metrics, "transport_connections_rejected_total")
		metricInc(a.metrics, "transport_ip_limit_rejected_total")
		return ErrIPConnectionLimit
	}
	a.total++
	a.byIP[ip]++
	a.activeGauge.Add(1)
	metricInc(a.metrics, "transport_connections_accepted_total")
	metricSetGauge(a.metrics, "transport_active_connections", a.activeGauge.Load())
	return nil
}

func (a *connectionAdmission) release(ip string) {
	a.mu.Lock()
	if a.total > 0 {
		a.total--
	}
	if count := a.byIP[ip]; count <= 1 {
		delete(a.byIP, ip)
	} else {
		a.byIP[ip] = count - 1
	}
	a.mu.Unlock()
	a.activeGauge.Add(-1)
	metricSetGauge(a.metrics, "transport_active_connections", a.activeGauge.Load())
}

type outboundMessage struct {
	kind websocket.MessageType
	data []byte
}

// ManagedWebSocketConn 是带治理能力的 WebSocket 会话。
// 业务只能通过 Read 和 Send 读写，出站数据会经过有界队列、写超时和慢连接保护。
type ManagedWebSocketConn struct {
	conn           *websocket.Conn
	config         WebSocketConfig
	ctx            context.Context
	cancel         context.CancelFunc
	done           chan struct{}
	outbound       chan outboundMessage
	closeOnce      sync.Once
	closeErr       error
	ip             string
	admission      *connectionAdmission
	connectionRate *tokenBucket
	ipRate         *tokenBucket
	accountRates   *keyedLimiter
	rateKeyMu      sync.RWMutex
	rateKey        string
	breaker        *CircuitBreaker
	breakerProbe   bool
	breakerOutcome atomic.Bool
	metrics        MetricsSink
	lastReadNanos  atomic.Int64
}

func newManagedWebSocketConn(parent context.Context, conn *websocket.Conn, ip string, config WebSocketConfig, admission *connectionAdmission, ipRate *tokenBucket, accountRates *keyedLimiter, breakerProbe bool) *ManagedWebSocketConn {
	ctx, cancel := context.WithCancel(parent)
	managed := &ManagedWebSocketConn{
		conn:           conn,
		config:         config,
		ctx:            ctx,
		cancel:         cancel,
		done:           make(chan struct{}),
		outbound:       make(chan outboundMessage, config.OutboundQueueSize),
		ip:             ip,
		admission:      admission,
		connectionRate: newTokenBucket(config.MessagesPerSecond, config.MessageBurst),
		ipRate:         ipRate,
		accountRates:   accountRates,
		breaker:        config.CircuitBreaker,
		breakerProbe:   breakerProbe,
		metrics:        config.Metrics,
	}
	managed.lastReadNanos.Store(time.Now().UnixNano())
	go managed.writeLoop()
	if config.IdleTimeout > 0 {
		go managed.idleLoop()
	}
	return managed
}

// Read 读取并按连接、来源地址和账号身份执行消息限流。
// 被限流的消息已经从网络读取，但不会进入业务路由，调用方可以继续读取下一条。
func (c *ManagedWebSocketConn) Read(ctx context.Context) (websocket.MessageType, []byte, error) {
	if c == nil || c.conn == nil {
		return 0, nil, errors.New("managed websocket connection is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	started := time.Now()
	kind, data, err := c.conn.Read(ctx)
	metricObserve(c.metrics, "transport_read_latency_seconds", time.Since(started).Seconds())
	if err != nil {
		metricInc(c.metrics, "transport_read_errors_total")
		return kind, data, err
	}
	metricInc(c.metrics, "transport_messages_received_total")
	metricAdd(c.metrics, "transport_bytes_received_total", uint64(len(data)))
	c.lastReadNanos.Store(time.Now().UnixNano())
	if !c.connectionRate.allow() || !c.ipRate.allow() || !c.accountRateAllowed() {
		metricInc(c.metrics, "transport_messages_rejected_total")
		metricInc(c.metrics, "transport_rate_limited_total")
		return kind, nil, ErrMessageRateLimited
	}
	return kind, data, nil
}

// Send 把消息放入有界出站队列，由独立写协程按超时策略发送。
func (c *ManagedWebSocketConn) Send(ctx context.Context, kind websocket.MessageType, data []byte) error {
	if c == nil {
		return errors.New("managed websocket connection is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	message := outboundMessage{kind: kind, data: append([]byte(nil), data...)}
	var timer *time.Timer
	var timerC <-chan time.Time
	if c.config.SlowClientTimeout > 0 {
		timer = time.NewTimer(c.config.SlowClientTimeout)
		timerC = timer.C
		defer timer.Stop()
	}
	select {
	case <-c.done:
		return context.Canceled
	case <-ctx.Done():
		return ctx.Err()
	case c.outbound <- message:
		return nil
	case <-timerC:
		metricInc(c.metrics, "transport_outbound_dropped_total")
		metricInc(c.metrics, "transport_slow_clients_closed_total")
		c.recordBreakerFailure()
		_ = c.Close(websocket.StatusPolicyViolation, "slow client")
		return ErrOutboundQueueFull
	default:
		if c.config.SlowClientTimeout > 0 {
			// 有等待计时器时，移除 default 分支，让调用方有短暂背压窗口。
			select {
			case <-c.done:
				return context.Canceled
			case <-ctx.Done():
				return ctx.Err()
			case c.outbound <- message:
				return nil
			case <-timerC:
				metricInc(c.metrics, "transport_outbound_dropped_total")
				metricInc(c.metrics, "transport_slow_clients_closed_total")
				c.recordBreakerFailure()
				_ = c.Close(websocket.StatusPolicyViolation, "slow client")
				return ErrOutboundQueueFull
			}
		}
		metricInc(c.metrics, "transport_outbound_dropped_total")
		metricInc(c.metrics, "transport_slow_clients_closed_total")
		c.recordBreakerFailure()
		_ = c.Close(websocket.StatusPolicyViolation, "slow client")
		return ErrOutboundQueueFull
	}
}

// SetRateKey 设置账号或玩家限流键，通常在登录成功后调用。
func (c *ManagedWebSocketConn) SetRateKey(key string) {
	if c == nil {
		return
	}
	c.rateKeyMu.Lock()
	c.rateKey = key
	c.rateKeyMu.Unlock()
}

// RateKey 返回当前账号或玩家限流键。
func (c *ManagedWebSocketConn) RateKey() string {
	if c == nil {
		return ""
	}
	c.rateKeyMu.RLock()
	defer c.rateKeyMu.RUnlock()
	return c.rateKey
}

// RemoteIP 返回经过解析的来源地址，适合日志和连接级指标使用。
func (c *ManagedWebSocketConn) RemoteIP() string {
	if c == nil {
		return ""
	}
	return c.ip
}

// Context 返回会在会话关闭或业务处理结束时结束的上下文。
func (c *ManagedWebSocketConn) Context() context.Context {
	if c == nil {
		return context.Background()
	}
	return c.ctx
}

// Close 关闭会话、底层连接和出站写协程，并释放连接准入额度。
func (c *ManagedWebSocketConn) Close(code websocket.StatusCode, reason string) error {
	if c == nil {
		return nil
	}
	c.closeOnce.Do(func() {
		close(c.done)
		c.cancel()
		c.closeErr = c.conn.Close(code, reason)
		if c.admission != nil {
			c.admission.release(c.ip)
		}
		if c.breakerProbe && !c.breakerOutcome.Swap(true) && c.breaker != nil {
			// 探测连接在没有发生写入失败的情况下正常结束，视为探测成功。
			c.breaker.Success()
		}
		metricInc(c.metrics, "transport_connections_closed_total")
	})
	return c.closeErr
}

func (c *ManagedWebSocketConn) writeLoop() {
	for {
		select {
		case <-c.done:
			return
		case message := <-c.outbound:
			started := time.Now()
			ctx, cancel := context.WithTimeout(c.ctx, c.config.WriteTimeout)
			err := c.conn.Write(ctx, message.kind, message.data)
			writeContextErr := ctx.Err()
			cancel()
			metricObserve(c.metrics, "transport_write_latency_seconds", time.Since(started).Seconds())
			if err != nil {
				if errors.Is(writeContextErr, context.DeadlineExceeded) {
					metricInc(c.metrics, "transport_write_timeout_total")
				} else {
					metricInc(c.metrics, "transport_write_errors_total")
				}
				c.recordBreakerFailure()
				_ = c.Close(websocket.StatusPolicyViolation, "write failed")
				return
			}
			metricInc(c.metrics, "transport_messages_sent_total")
			metricAdd(c.metrics, "transport_bytes_sent_total", uint64(len(message.data)))
			if c.breaker != nil {
				c.breakerOutcome.Store(true)
				c.breaker.Success()
			}
		}
	}
}

func (c *ManagedWebSocketConn) idleLoop() {
	interval := c.config.IdleTimeout / 2
	if interval <= 0 || interval > time.Second {
		interval = time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-c.done:
			return
		case now := <-ticker.C:
			lastRead := time.Unix(0, c.lastReadNanos.Load())
			if now.Sub(lastRead) <= c.config.IdleTimeout {
				continue
			}
			metricInc(c.metrics, "transport_idle_timeout_total")
			_ = c.Close(websocket.StatusGoingAway, "idle timeout")
			return
		}
	}
}

func (c *ManagedWebSocketConn) accountRateAllowed() bool {
	if c.accountRates == nil {
		return true
	}
	return c.accountRates.allow(c.RateKey())
}

func (c *ManagedWebSocketConn) recordBreakerFailure() {
	if c == nil || c.breaker == nil {
		return
	}
	c.breakerOutcome.Store(true)
	c.breaker.Failure()
}

// ManagedWebSocketSessionHandler 处理一条受治理的 WebSocket 会话。
type ManagedWebSocketSessionHandler func(context.Context, *ManagedWebSocketConn)

// NewManagedWebSocketHandler 创建带连接治理和出站队列的 WebSocket 处理器。
func NewManagedWebSocketHandler(config WebSocketConfig, handler ManagedWebSocketSessionHandler) http.HandlerFunc {
	config = config.normalize()
	admission := newConnectionAdmission(config)
	ipLimiters := newKeyedLimiter(config.IPMessagesPerSecond, config.IPMessageBurst, config.RateLimitKeyCapacity)
	accountLimiters := newKeyedLimiter(config.AccountMessagesPerSecond, config.AccountMessageBurst, config.RateLimitKeyCapacity)
	return func(writer http.ResponseWriter, request *http.Request) {
		ip := remoteIP(request.RemoteAddr)
		if config.Admission != nil {
			if err := config.Admission(request); err != nil {
				metricInc(config.Metrics, "transport_admission_rejected_total")
				http.Error(writer, err.Error(), http.StatusForbidden)
				return
			}
		}
		breakerProbe := false
		if config.CircuitBreaker != nil {
			var allowed bool
			allowed, breakerProbe = config.CircuitBreaker.allow()
			if !allowed {
				metricInc(config.Metrics, "transport_circuit_open_rejected_total")
				http.Error(writer, ErrCircuitOpen.Error(), http.StatusServiceUnavailable)
				return
			}
		}
		if err := admission.acquire(ip); err != nil {
			status := http.StatusTooManyRequests
			if errors.Is(err, ErrConnectionLimit) {
				status = http.StatusServiceUnavailable
			}
			http.Error(writer, err.Error(), status)
			return
		}
		conn, err := websocket.Accept(writer, request, &websocket.AcceptOptions{OriginPatterns: config.OriginPatterns})
		if err != nil {
			admission.release(ip)
			return
		}
		conn.SetReadLimit(config.MaxMessageBytes)
		managed := newManagedWebSocketConn(request.Context(), conn, ip, config, admission, ipLimitersFor(ipLimiters, ip), accountLimiters, breakerProbe)
		defer managed.Close(websocket.StatusNormalClosure, "session closed")
		if handler != nil {
			handler(managed.Context(), managed)
		}
	}
}

func ipLimitersFor(limiters *keyedLimiter, ip string) *tokenBucket {
	if limiters == nil {
		return nil
	}
	return limiters.bucketFor(ip)
}

func remoteIP(remoteAddr string) string {
	if host, _, err := net.SplitHostPort(remoteAddr); err == nil {
		return host
	}
	return remoteAddr
}

func metricInc(metrics MetricsSink, name string) {
	if collector, ok := metrics.(*MetricsCollector); ok {
		collector.Inc(name)
		return
	}
	if metrics != nil {
		metrics.RecordMetric(name, 1, MetricCounter)
	}
}

func metricAdd(metrics MetricsSink, name string, value uint64) {
	if value == 0 {
		return
	}
	if collector, ok := metrics.(*MetricsCollector); ok {
		collector.Add(name, value)
		return
	}
	if metrics != nil {
		metrics.RecordMetric(name, float64(value), MetricCounter)
	}
}

func metricSetGauge(metrics MetricsSink, name string, value int64) {
	if collector, ok := metrics.(*MetricsCollector); ok {
		collector.SetGauge(name, value)
		return
	}
	if metrics != nil {
		metrics.RecordMetric(name, float64(value), MetricGauge)
	}
}

func metricObserve(metrics MetricsSink, name string, value float64) {
	if collector, ok := metrics.(*MetricsCollector); ok {
		collector.Observe(name, value)
		return
	}
	if metrics != nil {
		metrics.RecordMetric(name, value, MetricHistogram)
	}
}
