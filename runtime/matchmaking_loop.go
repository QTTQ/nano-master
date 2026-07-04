package runtime

import "time"

// SetMatchmakingConfig 设置匹配排队超时、扫描周期和入场确认超时。
// 任一超时小于等于 0 表示关闭对应自动治理；interval 小于等于 0 表示关闭整条自动扫描循环。
func (r *Runtime) SetMatchmakingConfig(queueTimeout, interval, confirmTimeout time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.matchmakingQueueTimeout = queueTimeout
	r.matchmakingInterval = interval
	r.matchConfirmationTimeout = confirmTimeout
}

func (r *Runtime) startMatchmakingLoop() {
	r.mu.Lock()
	ctx := r.sceneRootCtx
	queueTimeout := r.matchmakingQueueTimeout
	interval := r.matchmakingInterval
	confirmTimeout := r.matchConfirmationTimeout
	started := r.started && !r.stopped
	r.mu.Unlock()

	if !started || ctx == nil || interval <= 0 || (queueTimeout <= 0 && confirmTimeout <= 0) {
		return
	}

	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-ticker.C:
				now := time.Now()
				if queueTimeout > 0 {
					if _, err := r.ExpireQueuedMatches(now, queueTimeout); err != nil {
						r.logEvent(LogLevelWarn, "matchmaking_queue_expire_failed", "", "", "", "failed to expire queued matches", map[string]string{
							"error": err.Error(),
						})
					}
				}
				if confirmTimeout > 0 {
					if _, err := r.expirePendingMatchConfirmations(now); err != nil {
						r.logEvent(LogLevelWarn, "matchmaking_confirmation_expire_failed", "", "", "", "failed to expire pending match confirmations", map[string]string{
							"error": err.Error(),
						})
					}
				}
			case <-ctx.Done():
				return
			}
		}
	}()
}
