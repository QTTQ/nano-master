package runtime

// SetMatchConfirmationTimeoutRequeue 设置 ready-check 超时后的整票回流策略。
// 开启后，未确认完成的整票会在超时后重新排回原队列；如果提供兜底队列，则统一回流到该队列，
// 这样业务可以把“确认失败后的再匹配”收敛到一个更宽松的候补入口。
func (r *Runtime) SetMatchConfirmationTimeoutRequeue(enabled bool, fallbackQueueID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.matchTimeoutRequeueEnabled = enabled
	r.matchTimeoutRequeueQueueID = fallbackQueueID
}

func (r *Runtime) matchConfirmationTimeoutRequeuePolicy() (bool, string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.matchTimeoutRequeueEnabled, r.matchTimeoutRequeueQueueID
}
