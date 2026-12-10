package turn

// TurnStartedEvent 表示某个行动者的回合已经开始。
//
// 表现层收到这个事件后应当开放对应行动者的输入，
// 或者开始播放敌方回合的表现。
type TurnStartedEvent struct {
	// ActorID 是当前行动者。
	ActorID string `json:"actorId"`
	// Side 是当前行动者阵营。
	Side Side `json:"side"`
	// Round 是当前回合数，从 1 开始。
	Round int `json:"round"`
}

// EventType 返回事件类型。
func (TurnStartedEvent) EventType() string {
	return "turn_started"
}

// TurnEndedEvent 表示某个行动者的回合已经结束。
type TurnEndedEvent struct {
	// ActorID 是刚结束回合的行动者。
	ActorID string `json:"actorId"`
	// Round 是结束时的回合数。
	Round int `json:"round"`
}

// EventType 返回事件类型。
func (TurnEndedEvent) EventType() string {
	return "turn_ended"
}

// BattleEndedEvent 表示回合战斗已经结束。
//
// 战斗结束后的评级统计、奖励结算和表现层收尾都应当由这个事件驱动，
// 而不是由某个行动者最后一次攻击命令驱动。
type BattleEndedEvent struct {
	// Outcome 是战斗结果。
	Outcome Outcome `json:"outcome"`
	// Round 是结束时的回合数。
	Round int `json:"round"`
	// Reason 是中止原因，仅在 OutcomeAborted 时有意义。
	Reason string `json:"reason,omitempty"`
}

// EventType 返回事件类型。
func (BattleEndedEvent) EventType() string {
	return "battle_ended"
}
