package runtime

import (
	"time"
)

// SetHeartbeatConfig 设置在线检测的超时与扫描周期。
// timeout 或 interval 小于等于 0 时表示关闭心跳超时检测。
func (r *Runtime) SetHeartbeatConfig(timeout, interval time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.heartbeatTimeout = timeout
	r.heartbeatInterval = interval
}

// RecordHeartbeat 记录一次玩家心跳。
// 业务接入层可以在收到 ping/pong 或业务心跳包时调用它刷新在线时间。
func (r *Runtime) RecordHeartbeat(playerID string) {
	if playerID == "" {
		return
	}
	r.heartbeats.Store(playerID, time.Now())
}

// IsPlayerOnline 返回玩家当前是否仍有活动连接。
func (r *Runtime) IsPlayerOnline(playerID string) bool {
	playerCtx := r.gateway.Player(playerID)
	if playerCtx == nil {
		return false
	}
	return playerCtx.Connection() != nil
}

func (r *Runtime) startHeartbeatLoop() {
	r.mu.Lock()
	ctx := r.sceneRootCtx
	timeout := r.heartbeatTimeout
	interval := r.heartbeatInterval
	started := r.started && !r.stopped
	r.mu.Unlock()

	if !started || ctx == nil || timeout <= 0 || interval <= 0 {
		return
	}

	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-ticker.C:
				r.disconnectTimedOutPlayers(timeout)
			case <-ctx.Done():
				return
			}
		}
	}()
}

func (r *Runtime) disconnectTimedOutPlayers(timeout time.Duration) {
	now := time.Now()
	for _, playerCtx := range r.gateway.Players() {
		if playerCtx == nil || playerCtx.Connection() == nil {
			continue
		}
		value, ok := r.heartbeats.Load(playerCtx.ID())
		if !ok {
			continue
		}
		lastSeen, ok := value.(time.Time)
		if !ok {
			continue
		}
		if now.Sub(lastSeen) <= timeout {
			continue
		}
		connectionID := playerCtx.ConnectionID()
		if connectionID == "" {
			continue
		}
		_ = r.DisconnectPlayer(playerCtx.ID())
		zoneID, sceneID := playerCtx.Location()
		r.metricInc("heartbeat_timeout_disconnect_total")
		r.logEvent(LogLevelWarn, "heartbeat_timeout_disconnect", playerCtx.ID(), zoneID, sceneID, "heartbeat timeout disconnected player", map[string]string{
			"connectionId": connectionID,
		})
	}
}
