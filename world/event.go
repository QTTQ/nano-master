package world

import "time"

// Event 是场景向外广播的统一事件接口。
type Event interface {
	EventType() string
}

// ActorEnteredEvent 表示一个 Actor 进入场景。
type ActorEnteredEvent struct {
	ActorID string    `json:"actorId"`
	Kind    ActorKind `json:"kind"`
	X       int       `json:"x"`
	Y       int       `json:"y"`
}

// EventType 返回事件类型。
func (ActorEnteredEvent) EventType() string {
	return "actor_entered"
}

// ActorLeftEvent 表示一个 Actor 离开场景。
type ActorLeftEvent struct {
	ActorID string    `json:"actorId"`
	Kind    ActorKind `json:"kind"`
	X       int       `json:"x"`
	Y       int       `json:"y"`
}

// EventType 返回事件类型。
func (ActorLeftEvent) EventType() string {
	return "actor_left"
}

// ActorMovedEvent 表示一个 Actor 在场景内发生了一次移动。
type ActorMovedEvent struct {
	ActorID string    `json:"actorId"`
	Kind    ActorKind `json:"kind"`
	X       int       `json:"x"`
	Y       int       `json:"y"`
}

// EventType 返回事件类型。
func (ActorMovedEvent) EventType() string {
	return "actor_moved"
}

// ActorCastStartedEvent 表示施法已经进入前摇或读条阶段。
type ActorCastStartedEvent struct {
	CasterID            string    `json:"casterId"`
	CasterKind          ActorKind `json:"casterKind"`
	TargetID            string    `json:"targetId,omitempty"`
	TargetKind          ActorKind `json:"targetKind,omitempty"`
	SkillID             string    `json:"skillId"`
	CastTime            int64     `json:"castTime"`
	CompleteAtUnixMilli int64     `json:"completeAtUnixMilli"`
}

// EventType 返回事件类型。
func (ActorCastStartedEvent) EventType() string {
	return "actor_cast_started"
}

// ActorCastInterruptedEvent 表示施法在完成前被中断。
type ActorCastInterruptedEvent struct {
	CasterID   string    `json:"casterId"`
	CasterKind ActorKind `json:"casterKind"`
	TargetID   string    `json:"targetId,omitempty"`
	TargetKind ActorKind `json:"targetKind,omitempty"`
	SkillID    string    `json:"skillId"`
	Reason     string    `json:"reason"`
}

// EventType 返回事件类型。
func (ActorCastInterruptedEvent) EventType() string {
	return "actor_cast_interrupted"
}

// ActorCastCompletedEvent 表示施法已经完成，即将进入实际伤害或治疗结算。
type ActorCastCompletedEvent struct {
	CasterID    string    `json:"casterId"`
	CasterKind  ActorKind `json:"casterKind"`
	TargetID    string    `json:"targetId,omitempty"`
	TargetKind  ActorKind `json:"targetKind,omitempty"`
	SkillID     string    `json:"skillId"`
	CompletedAt time.Time `json:"completedAt"`
}

// EventType 返回事件类型。
func (ActorCastCompletedEvent) EventType() string {
	return "actor_cast_completed"
}

// ActorAttackedEvent 表示一次攻击事件已经在场景内结算。
type ActorAttackedEvent struct {
	AttackerID       string                 `json:"attackerId"`
	AttackerKind     ActorKind              `json:"attackerKind"`
	TargetID         string                 `json:"targetId"`
	TargetKind       ActorKind              `json:"targetKind"`
	Kind             CombatActionKind       `json:"kind"`
	SkillID          string                 `json:"skillId,omitempty"`
	EffectID         string                 `json:"effectId,omitempty"`
	Damage           int                    `json:"damage"`
	Mitigated        int                    `json:"mitigated,omitempty"`
	BlockedDamage    int                    `json:"blockedDamage,omitempty"`
	GlancingDamage   int                    `json:"glancingDamage,omitempty"`
	PreventedDamage  int                    `json:"preventedDamage,omitempty"`
	BarrierAbsorbed  int                    `json:"barrierAbsorbed,omitempty"`
	Absorbed         int                    `json:"absorbed,omitempty"`
	ShieldPenetrated int                    `json:"shieldPenetrated,omitempty"`
	RemainingBarrier int                    `json:"remainingBarrier,omitempty"`
	RemainingShield  int                    `json:"remainingShield,omitempty"`
	RemainingHealth  int                    `json:"remainingHealth"`
	Missed           bool                   `json:"missed,omitempty"`
	Immune           bool                   `json:"immune,omitempty"`
	Blocked          bool                   `json:"blocked,omitempty"`
	PerfectBlocked   bool                   `json:"perfectBlocked,omitempty"`
	Glancing         bool                   `json:"glancing,omitempty"`
	Executed         bool                   `json:"executed,omitempty"`
	FatalProtected   bool                   `json:"fatalProtected,omitempty"`
	BarrierBroken    bool                   `json:"barrierBroken,omitempty"`
	ShieldBroken     bool                   `json:"shieldBroken,omitempty"`
	Tags             []CombatTag            `json:"tags,omitempty"`
	Critical         bool                   `json:"critical,omitempty"`
	Formula          *CombatFormulaSnapshot `json:"formula,omitempty"`
}

// EventType 返回事件类型。
func (ActorAttackedEvent) EventType() string {
	return "actor_attacked"
}

// ActorHealedEvent 表示一次治疗事件已经在场景内结算。
type ActorHealedEvent struct {
	CasterID        string                 `json:"casterId"`
	CasterKind      ActorKind              `json:"casterKind"`
	TargetID        string                 `json:"targetId"`
	TargetKind      ActorKind              `json:"targetKind"`
	EffectID        string                 `json:"effectId,omitempty"`
	Amount          int                    `json:"amount"`
	RemainingHealth int                    `json:"remainingHealth"`
	Formula         *CombatFormulaSnapshot `json:"formula,omitempty"`
}

// EventType 返回事件类型。
func (ActorHealedEvent) EventType() string {
	return "actor_healed"
}

// ActorShieldedEvent 表示一次护盾施加事件已经在场景内结算。
type ActorShieldedEvent struct {
	CasterID         string      `json:"casterId"`
	CasterKind       ActorKind   `json:"casterKind"`
	TargetID         string      `json:"targetId"`
	TargetKind       ActorKind   `json:"targetKind"`
	Layer            ShieldLayer `json:"layer,omitempty"`
	EffectID         string      `json:"effectId,omitempty"`
	Amount           int         `json:"amount"`
	RemainingBarrier int         `json:"remainingBarrier,omitempty"`
	RemainingShield  int         `json:"remainingShield"`
}

// EventType 返回事件类型。
func (ActorShieldedEvent) EventType() string {
	return "actor_shielded"
}

// ActorDiedEvent 表示目标在场景中死亡。
type ActorDiedEvent struct {
	ActorID    string    `json:"actorId"`
	TemplateID string    `json:"templateId,omitempty"`
	Kind       ActorKind `json:"kind"`
	X          int       `json:"x"`
	Y          int       `json:"y"`
}

// EventType 返回事件类型。
func (ActorDiedEvent) EventType() string {
	return "actor_died"
}

// ActorRevivedEvent 表示目标在场景中完成复活。
type ActorRevivedEvent struct {
	ActorID string    `json:"actorId"`
	Kind    ActorKind `json:"kind"`
	X       int       `json:"x"`
	Y       int       `json:"y"`
	Health  int       `json:"health"`
}

// EventType 返回事件类型。
func (ActorRevivedEvent) EventType() string {
	return "actor_revived"
}
