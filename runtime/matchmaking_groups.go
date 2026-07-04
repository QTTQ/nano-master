package runtime

// SetMatchQueueGroup 为一个主匹配队列配置可共同撮合的兼容队列。
// 这个入口只做轻量聚合，让业务可以把“段位队列”“模式子队列”等票据汇总到一个主队列上撮合，
// 避免为了常见 MMO / 竞技场场景引入额外的复杂调度器。
func (r *Runtime) SetMatchQueueGroup(queueID string, compatibleQueueIDs ...string) {
	r.matchmaking.SetQueueGroup(queueID, compatibleQueueIDs...)
}
