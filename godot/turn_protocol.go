package godot

import "errors"

// 回合制协议消息类型。
//
// 回合制命令与实时命令共用同一套 Envelope，因此 Cocos、Godot 和浏览器客户端
// 不需要为回合制单独实现连接、心跳和重连。
const (
	// MessageTurnRating 是客户端为当前行动者提交评级的命令。
	MessageTurnRating MessageType = "turn_rating"
	// MessageTurnAction 是客户端为当前行动者提交行动的命令。
	MessageTurnAction MessageType = "turn_action"
	// MessageTurnState 是服务端下发的回合战斗权威状态。
	MessageTurnState MessageType = "turn_state"
)

// TurnActionKind 是回合制行动的命令类别。
//
// 它与 world.CombatActionKind 一一对应，但在协议层独立定义，
// 避免协议包反向依赖世界层实现。
type TurnActionKind string

const (
	// TurnActionKindBasic 表示普通攻击。
	TurnActionKindBasic TurnActionKind = "basic"
	// TurnActionKindSkill 表示技能攻击。
	TurnActionKindSkill TurnActionKind = "skill"
)

// TurnRatingCommand 是客户端为当前行动者提交评级的命令。
//
// EffectID 是业务自定义凭证：低风险场景可以直接放评级字符串（端侧评测完就把结果报上来），
// 高风险场景可以放录音标识或行动令牌，由服务端复核后再解析成评级。
//
// 评级必须在行动命令之前提交，这样伤害结算才能在场景 Tick 中同步读取，
// 不会因为端侧评测这类耗时调用阻塞权威循环。
type TurnRatingCommand struct {
	PlayerID string `json:"playerId"`
	EffectID string `json:"effectId"`
}

// Validate 校验评级命令的稳定身份字段。
func (command TurnRatingCommand) Validate() error {
	if command.PlayerID == "" {
		return errors.New("turn rating player id is required")
	}
	if command.EffectID == "" {
		return errors.New("turn rating effect id is required")
	}
	return nil
}

// TurnActionCommand 是客户端为当前行动者提交行动的命令。
//
// 它不包含伤害数值：伤害始终由服务端的 DamageCalculator 裁定，
// 客户端只能表达"打谁"和"用哪个技能"。
type TurnActionCommand struct {
	PlayerID string         `json:"playerId"`
	TargetID string         `json:"targetId"`
	Kind     TurnActionKind `json:"kind"`
	SkillID  string         `json:"skillId,omitempty"`
}

// Validate 校验行动命令必须带目标与合法行动类别。
func (command TurnActionCommand) Validate() error {
	if command.PlayerID == "" {
		return errors.New("turn action player id is required")
	}
	if command.TargetID == "" {
		return errors.New("turn action target id is required")
	}
	switch command.Kind {
	case TurnActionKindBasic:
		return nil
	case TurnActionKindSkill:
		if command.SkillID == "" {
			return errors.New("turn action skill id is required for skill kind")
		}
		return nil
	default:
		return errors.New("unsupported turn action kind")
	}
}

// TurnState 是服务端下发的回合战斗权威状态。
//
// 回合制状态必须靠权威状态推送，而不能只依赖事件流：
// 场景事件通道在消费不及时会丢弃事件，客户端重连后也可能错过中间事件。
// 状态推送保证客户端总能收敛到正确的当前回合。
type TurnState struct {
	// Phase 是当前阶段：idle / awaiting_actor / enemy_turn / ended。
	Phase string `json:"phase"`
	// Round 是当前回合数，从 1 开始。
	Round int `json:"round"`
	// MaxRounds 是回合上限；0 表示不限制。
	MaxRounds int `json:"maxRounds,omitempty"`
	// CurrentActorID 是当前行动者；战斗结束后为空。
	CurrentActorID string `json:"currentActorId,omitempty"`
	// CurrentSide 是当前行动者阵营：player / enemy。
	CurrentSide string `json:"currentSide,omitempty"`
	// Ended 表示战斗是否已经结束。
	Ended bool `json:"ended"`
	// Outcome 是战斗结果：victory / defeat / draw / aborted；未结束时省略。
	Outcome string `json:"outcome,omitempty"`
	// LastRating 是当前行动者本次已提交的评级；未提交时省略。
	//
	// 客户端靠它区分"没听清，请再念一遍"（pending）和"念错了"（fail），
	// 前者不计失败也不耗回合，应当提示重念而不是播放失败表现。
	LastRating string `json:"lastRating,omitempty"`
	// LastDamage 是最近一次行动结算出的伤害；没有结算时省略。
	LastDamage int `json:"lastDamage,omitempty"`
	// LastAction 是最近一次结算的行动明细；没有结算时省略。
	//
	// 表现层需要它才能播放"谁打谁、打了多少、为什么是这个数"：
	// 只有伤害数字而没有攻击方与目标，客户端无法决定飘字落在谁头上，
	// 也无法区分"念错了所以 0 伤害"和"这一回合本来就没出手"。
	LastAction *TurnActionResult `json:"lastAction,omitempty"`
	// Participants 是参战双方的权威生命状态。
	Participants []TurnParticipantState `json:"participants,omitempty"`
}

// TurnActionResult 描述最近一次结算的行动结果。
//
// 它是权威结算结果的转述，不是新的裁定：伤害数值始终由服务端伤害计算器给出，
// 客户端只能拿来表现，不能据此自行推算或覆盖生命值。
type TurnActionResult struct {
	// AttackerID 是行动发起者。
	AttackerID string `json:"attackerId"`
	// TargetID 是行动目标。
	TargetID string `json:"targetId"`
	// SkillID 是本次行动使用的功法；普攻为空。
	SkillID string `json:"skillId,omitempty"`
	// Kind 是行动类别：basic / skill。
	Kind string `json:"kind"`
	// Damage 是本次结算造成的伤害，由业务的 DamageCalculator 决定。
	Damage int `json:"damage"`
	// Formula 是结算公式的语义标签，由业务自定义，例如 "crit" / "blocked"。
	//
	// 表现层用它决定播放哪种反馈：不同结算路径的演出完全不同，
	// 而"0 伤害"本身无法区分"没打中"和"被免疫"。
	Formula string `json:"formula,omitempty"`
	// Rating 是结算时读取到的评级；敌方行动等不受评级驱动的情况为空。
	Rating string `json:"rating,omitempty"`
}

// TurnParticipantState 是回合战斗中一名参战者的权威状态。
type TurnParticipantState struct {
	ActorID string `json:"actorId"`
	Side    string `json:"side"`
	Health  int    `json:"health"`
	MaxHP   int    `json:"maxHP"`
	Alive   bool   `json:"alive"`
}
