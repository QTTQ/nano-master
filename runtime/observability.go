package runtime

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/QTTQ/nano-masterai/gm"
)

// LogLevel 表示运行时日志级别。
type LogLevel string

const (
	// LogLevelInfo 表示普通运行信息。
	LogLevelInfo LogLevel = "info"
	// LogLevelWarn 表示需要关注但不一定失败的事件。
	LogLevelWarn LogLevel = "warn"
	// LogLevelError 表示执行失败或异常事件。
	LogLevelError LogLevel = "error"
)

// LogEntry 表示一条统一运行时日志。
// 这里保留稳定字段，方便业务直接桥接到 slog、zap 或外部日志平台。
type LogEntry struct {
	Time     time.Time         `json:"time"`
	Level    LogLevel          `json:"level"`
	Event    string            `json:"event"`
	PlayerID string            `json:"playerId,omitempty"`
	ZoneID   string            `json:"zoneId,omitempty"`
	SceneID  string            `json:"sceneId,omitempty"`
	Message  string            `json:"message,omitempty"`
	Fields   map[string]string `json:"fields,omitempty"`
}

// Logger 定义运行时日志挂点。
type Logger interface {
	Log(entry LogEntry)
}

// Metrics 提供轻量级内存指标计数器。
// 框架默认保留这份聚合数据，业务也可以周期性拉取后转发到外部监控系统。
type Metrics struct {
	mu       sync.RWMutex
	counters map[string]uint64
}

// NewMetrics 创建指标集合。
func NewMetrics() *Metrics {
	return &Metrics{
		counters: map[string]uint64{},
	}
}

// Add 给指定指标增加一个值。
func (m *Metrics) Add(name string, delta uint64) {
	if m == nil || name == "" || delta == 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.counters[name] += delta
}

// Inc 给指定指标加一。
func (m *Metrics) Inc(name string) {
	m.Add(name, 1)
}

// Snapshot 返回当前所有指标计数快照。
func (m *Metrics) Snapshot() map[string]uint64 {
	if m == nil {
		return map[string]uint64{}
	}
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make(map[string]uint64, len(m.counters))
	for key, value := range m.counters {
		out[key] = value
	}
	return out
}

// AuditEvent 表示一条关键行为审计事件。
type AuditEvent struct {
	Time     time.Time         `json:"time"`
	Type     string            `json:"type"`
	PlayerID string            `json:"playerId,omitempty"`
	ZoneID   string            `json:"zoneId,omitempty"`
	SceneID  string            `json:"sceneId,omitempty"`
	Fields   map[string]string `json:"fields,omitempty"`
}

// AuditSink 定义关键事件审计挂点。
type AuditSink interface {
	Record(event AuditEvent)
}

// RuntimeDiagnostics 表示一份运行时排障快照。
type RuntimeDiagnostics struct {
	GeneratedAt       time.Time         `json:"generatedAt"`
	ConnectionCount   int               `json:"connectionCount"`
	OnlinePlayerCount int               `json:"onlinePlayerCount"`
	Zones             []ZoneDiagnostics `json:"zones"`
}

// ZoneDiagnostics 表示单个区域的排障视图。
type ZoneDiagnostics struct {
	ZoneID     string             `json:"zoneId"`
	SceneCount int                `json:"sceneCount"`
	Scenes     []SceneDiagnostics `json:"scenes"`
}

// SceneDiagnostics 表示单个场景的排障视图。
type SceneDiagnostics struct {
	SceneID                   string        `json:"sceneId"`
	TickInterval              time.Duration `json:"tickInterval"`
	TickCount                 int64         `json:"tickCount"`
	SyncVersion               uint64        `json:"syncVersion"`
	PlayerCount               int           `json:"playerCount"`
	ActorCount                int           `json:"actorCount"`
	PendingCommandCount       int           `json:"pendingCommandCount"`
	AOIRadius                 int           `json:"aoiRadius"`
	EventWindowSize           int           `json:"eventWindowSize"`
	StoredEventCount          int           `json:"storedEventCount"`
	DroppedRealtimeEventCount uint64        `json:"droppedRealtimeEventCount,omitempty"`
	OldestEventVersion        uint64        `json:"oldestEventVersion,omitempty"`
	NewestEventVersion        uint64        `json:"newestEventVersion,omitempty"`
}

// SetLogger 设置运行时日志器。
func (r *Runtime) SetLogger(logger Logger) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.logger = logger
}

// Logger 返回当前运行时日志器。
func (r *Runtime) Logger() Logger {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.logger
}

// Metrics 返回运行时指标集合。
func (r *Runtime) Metrics() *Metrics {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.metrics
}

// SetAuditSink 设置运行时审计接收器。
func (r *Runtime) SetAuditSink(sink AuditSink) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.auditSink = sink
}

// AuditSink 返回当前运行时审计接收器。
func (r *Runtime) AuditSink() AuditSink {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.auditSink
}

// Diagnostics 返回一份适合排查在线热点和场景积压的统一快照。
func (r *Runtime) Diagnostics() RuntimeDiagnostics {
	zones := r.world.Zones()
	sort.Slice(zones, func(i, j int) bool {
		return zones[i].ID() < zones[j].ID()
	})

	zoneDiagnostics := make([]ZoneDiagnostics, 0, len(zones))
	for _, zone := range zones {
		scenes := zone.Scenes()
		sort.Slice(scenes, func(i, j int) bool {
			return scenes[i].ID() < scenes[j].ID()
		})

		sceneDiagnostics := make([]SceneDiagnostics, 0, len(scenes))
		for _, scene := range scenes {
			window := scene.EventWindowStatus()
			sceneDiagnostics = append(sceneDiagnostics, SceneDiagnostics{
				SceneID:                   scene.ID(),
				TickInterval:              scene.TickInterval(),
				TickCount:                 scene.TickCount(),
				SyncVersion:               scene.SyncVersion(),
				PlayerCount:               scene.PlayerCount(),
				ActorCount:                scene.ActorCount(),
				PendingCommandCount:       scene.PendingCommandCount(),
				AOIRadius:                 scene.AOIRadius(),
				EventWindowSize:           window.ConfiguredSize,
				StoredEventCount:          window.StoredEvents,
				DroppedRealtimeEventCount: window.DroppedEvents,
				OldestEventVersion:        window.OldestVersion,
				NewestEventVersion:        window.NewestVersion,
			})
		}

		zoneDiagnostics = append(zoneDiagnostics, ZoneDiagnostics{
			ZoneID:     zone.ID(),
			SceneCount: len(sceneDiagnostics),
			Scenes:     sceneDiagnostics,
		})
	}

	onlinePlayers := 0
	for _, playerCtx := range r.gateway.Players() {
		if playerCtx != nil && playerCtx.Connection() != nil {
			onlinePlayers++
		}
	}

	return RuntimeDiagnostics{
		GeneratedAt:       time.Now(),
		ConnectionCount:   r.gateway.ConnectionCount(),
		OnlinePlayerCount: onlinePlayers,
		Zones:             zoneDiagnostics,
	}
}

type runtimeGMObserver struct {
	runtime *Runtime
}

// OnExecute 在 GM 指令执行完成后统一补指标、日志和审计。
// 这样运行时外部不需要再额外包一层重复埋点逻辑。
func (o runtimeGMObserver) OnExecute(_ context.Context, req gm.Request, _ gm.Result, err error) {
	if o.runtime == nil {
		return
	}
	fields := map[string]string{
		"command": req.Name,
		"status":  "ok",
	}
	level := LogLevelInfo
	if err != nil {
		fields["status"] = "error"
		level = LogLevelError
	}
	o.runtime.metricInc("gm_execute_total")
	o.runtime.logEvent(level, "gm_execute", "", "", "", "gm command executed", fields)
	o.runtime.auditEvent("gm_execute", "", "", "", fields)
}

func (r *Runtime) metricInc(name string) {
	metrics := r.Metrics()
	if metrics == nil {
		return
	}
	metrics.Inc(name)
}

func (r *Runtime) logEvent(level LogLevel, event, playerID, zoneID, sceneID, message string, fields map[string]string) {
	logger := r.Logger()
	if logger == nil {
		return
	}
	logger.Log(LogEntry{
		Time:     time.Now(),
		Level:    level,
		Event:    event,
		PlayerID: playerID,
		ZoneID:   zoneID,
		SceneID:  sceneID,
		Message:  message,
		Fields:   cloneFields(fields),
	})
}

func (r *Runtime) auditEvent(eventType, playerID, zoneID, sceneID string, fields map[string]string) {
	sink := r.AuditSink()
	if sink == nil {
		return
	}
	sink.Record(AuditEvent{
		Time:     time.Now(),
		Type:     eventType,
		PlayerID: playerID,
		ZoneID:   zoneID,
		SceneID:  sceneID,
		Fields:   cloneFields(fields),
	})
}

func cloneFields(fields map[string]string) map[string]string {
	if len(fields) == 0 {
		return nil
	}
	out := make(map[string]string, len(fields))
	for key, value := range fields {
		out[key] = value
	}
	return out
}
