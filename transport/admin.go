package transport

import (
	"encoding/json"
	"net/http"
	"sync/atomic"
	"time"
)

// AdminConfig 定义管理 HTTP 处理器的选项。
type AdminConfig struct {
	// MetricsCollector 可选；设置后 /metrics 端点返回 Prometheus 格式指标。
	MetricsCollector *MetricsCollector
	// SceneStats 可选；场景统计信息，由运行时定期设置。
	SceneStats func() []SceneStat
	// Version 可选；框架版本号。
	Version string
	// StartTime 可选；服务启动时间。
	StartTime time.Time
}

// SceneStat 表示一个场景的运行统计信息。
type SceneStat struct {
	ID        string `json:"id"`
	ActorCount int   `json:"actorCount"`
	TickCount  int64 `json:"tickCount"`
	Version    uint64 `json:"version"`
}

// NewAdminHandler 创建管理 HTTP 处理器。
// 它聚合 /health、/metrics、/debug 等端点，方便运维查看服务状态。
// 使用方式：
//
//	mux := http.NewServeMux()
//	admin := transport.NewAdminHandler(transport.AdminConfig{
//	    MetricsCollector: metrics,
//	    Version: "0.7.0",
//	    StartTime: time.Now(),
//	})
//	mux.Handle("/health", admin)
//	mux.Handle("/metrics", admin)
//	mux.Handle("/debug", admin)
func NewAdminHandler(config AdminConfig) http.Handler {
	mux := http.NewServeMux()

	// /health - 健康检查
	mux.HandleFunc("/health", func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(writer).Encode(map[string]interface{}{
			"status":    "ok",
			"version":   config.Version,
			"uptime":    time.Since(config.StartTime).Seconds(),
		})
	})

	// /metrics - Prometheus 指标
	if config.MetricsCollector != nil {
		metricsHandler := PrometheusHandler(config.MetricsCollector)
		mux.Handle("/metrics", metricsHandler)
	}

	// /debug - 调试信息
	mux.HandleFunc("/debug", func(writer http.ResponseWriter, _ *http.Request) {
		info := map[string]interface{}{
			"version": config.Version,
			"uptime":  time.Since(config.StartTime).Seconds(),
		}
		if config.SceneStats != nil {
			info["scenes"] = config.SceneStats()
		}
		if config.MetricsCollector != nil {
			info["metrics"] = config.MetricsCollector.Snapshot()
		}

		writer.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(writer).Encode(info)
	})

	return mux
}

// AtomicInt64 提供原子 int64 的方便包装。
// 用于在不需要独立包的情况下向 Admin 暴露计数器。
type AtomicInt64 struct {
	value atomic.Int64
}

// NewAtomicInt64 创建一个原子计数器。
func NewAtomicInt64(initial int64) *AtomicInt64 {
	c := &AtomicInt64{}
	c.value.Store(initial)
	return c
}

// Inc 增加计数器的值。
func (c *AtomicInt64) Inc(delta int64) int64 {
	return c.value.Add(delta)
}

// Load 返回当前值。
func (c *AtomicInt64) Load() int64 {
	return c.value.Load()
}