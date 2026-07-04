package runtime

// SetMatchConfirmationRejectRequeue 设置玩家主动拒绝 ready-check 时的整票回流策略。
// 开启后，业务仍然沿用 RejectMatchEntry(..., true) 这个简单入口；如果提供兜底队列，
// 整票会统一回流到该队列，方便把“拒绝后再排”收敛到更宽松或更低优先级的匹配入口。
func (r *Runtime) SetMatchConfirmationRejectRequeue(enabled bool, fallbackQueueID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.matchRejectRequeueEnabled = enabled
	r.matchRejectRequeueQueueID = fallbackQueueID
}

func (r *Runtime) matchConfirmationRejectRequeuePolicy() (bool, string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.matchRejectRequeueEnabled, r.matchRejectRequeueQueueID
}
