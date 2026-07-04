package world

// CombatActionKind 表示一次战斗动作的类别。
// 这里先区分普攻和技能，后续可以继续扩展为治疗、护盾、召唤等动作。
type CombatActionKind string

const (
	// CombatActionBasic 表示普通攻击。
	CombatActionBasic CombatActionKind = "basic"
	// CombatActionSkill 表示技能攻击。
	CombatActionSkill CombatActionKind = "skill"
)

// ShieldLayer 表示护盾层的逻辑类别。
// 目前先区分普通护盾和优先屏障，后续可以继续扩展更多护盾层。
type ShieldLayer string

const (
	// ShieldLayerNormal 表示普通护盾层。
	ShieldLayerNormal ShieldLayer = "shield"
	// ShieldLayerBarrier 表示优先屏障层。
	ShieldLayerBarrier ShieldLayer = "barrier"
)

// CombatTag 表示一次战斗结果可供上层消费的语义标签。
// 它用于让副本、Boss、团战或战报逻辑消费结果，而不必重新解读一堆布尔字段。
type CombatTag string

const (
	// CombatTagMissed 表示本次攻击未命中目标。
	CombatTagMissed CombatTag = "missed"
	// CombatTagImmune 表示本次命中成立，但伤害被免疫层完全吞掉。
	CombatTagImmune CombatTag = "immune"
	// CombatTagBlocked 表示本次命中触发了普通格挡并减免了部分伤害。
	CombatTagBlocked CombatTag = "blocked"
	// CombatTagPerfectBlocked 表示本次命中被完美格挡，最终未造成伤害。
	CombatTagPerfectBlocked CombatTag = "perfect_blocked"
	// CombatTagGlancing 表示本次命中属于偏斜命中，只造成折损后的伤害。
	CombatTagGlancing CombatTag = "glancing"
	// CombatTagCritical 表示本次命中触发了暴击。
	CombatTagCritical CombatTag = "critical"
	// CombatTagExecuted 表示目标已进入斩杀区间，本次命中直接得到致死裁定。
	CombatTagExecuted CombatTag = "executed"
	// CombatTagFatalProtected 表示目标触发了濒死保护，本次命中未能直接击杀。
	CombatTagFatalProtected CombatTag = "fatal_protected"
	// CombatTagBarrierBroken 表示本次命中打碎了目标屏障层。
	CombatTagBarrierBroken CombatTag = "barrier_broken"
	// CombatTagShieldBroken 表示本次命中打碎了目标护盾层。
	CombatTagShieldBroken CombatTag = "shield_broken"
)

// CombatAction 表示一次待结算的战斗动作输入。
type CombatAction struct {
	Kind       CombatActionKind
	SkillID    string
	AttackerID string
	TargetID   string
	BaseDamage int
	Attacker   *SceneActor
	Target     *SceneActor
}

// CombatFormulaSnapshot 表示一次数值公式聚合的阶段分解快照。
// 它用于把“为什么这次伤害/治疗会得到这个结果”暴露给战报、GM 排障和运行时审计系统。
type CombatFormulaSnapshot struct {
	Kind               string `json:"kind"`
	Base               int    `json:"base"`
	AfterSourceFlat    int    `json:"afterSourceFlat"`
	AfterTargetFlat    int    `json:"afterTargetFlat"`
	AfterSourcePercent int    `json:"afterSourcePercent"`
	AfterTargetPercent int    `json:"afterTargetPercent"`
	AfterFinalPercent  int    `json:"afterFinalPercent"`
	Final              int    `json:"final"`
}

// CombatResult 表示一次战斗结算的输出。
// Resolver 负责给出“应该造成什么结果”，真正把结果写回 Actor 状态由 Scene 统一完成。
type CombatResult struct {
	Damage           int
	Mitigated        int
	BlockedDamage    int
	GlancingDamage   int
	PreventedDamage  int
	BarrierAbsorbed  int
	Absorbed         int
	ShieldPenetrated int
	RemainingBarrier int
	RemainingShield  int
	RemainingHealth  int
	Applied          bool
	Died             bool
	Missed           bool
	Immune           bool
	Blocked          bool
	PerfectBlocked   bool
	Glancing         bool
	Executed         bool
	FatalProtected   bool
	BarrierBroken    bool
	ShieldBroken     bool
	Critical         bool
	Formula          *CombatFormulaSnapshot
}

// Tags 返回一次战斗结果可供上层逻辑直接消费的语义标签。
// 这里保持为派生数据，避免底层在多处重复维护相同状态。
func (r CombatResult) Tags() []CombatTag {
	tags := make([]CombatTag, 0, 8)
	if r.Missed {
		tags = append(tags, CombatTagMissed)
	}
	if r.Immune {
		tags = append(tags, CombatTagImmune)
	}
	if r.Blocked {
		tags = append(tags, CombatTagBlocked)
	}
	if r.PerfectBlocked {
		tags = append(tags, CombatTagPerfectBlocked)
	}
	if r.Glancing {
		tags = append(tags, CombatTagGlancing)
	}
	if r.Critical {
		tags = append(tags, CombatTagCritical)
	}
	if r.Executed {
		tags = append(tags, CombatTagExecuted)
	}
	if r.FatalProtected {
		tags = append(tags, CombatTagFatalProtected)
	}
	if r.BarrierBroken {
		tags = append(tags, CombatTagBarrierBroken)
	}
	if r.ShieldBroken {
		tags = append(tags, CombatTagShieldBroken)
	}
	return tags
}

// CombatResolver 负责把战斗动作解析成可落地的结算结果。
// Scene 只负责提交动作和广播事件，具体伤害计算可以由外部替换。
type CombatResolver interface {
	Resolve(scene *Scene, action CombatAction) (CombatResult, bool)
}

// DamageCalculator 负责计算最终伤害。
// 这里预留给属性、装备、Buff、抗性等系统继续叠加规则。
type DamageCalculator interface {
	Calculate(scene *Scene, action CombatAction, attacker, target *SceneActor) CombatResult
}

// DefaultCombatResolver 是默认战斗结算器。
// 它只做最小判断和扣血，不把公式硬编码在场景命令分支里。
type DefaultCombatResolver struct {
	calculator DamageCalculator
}

// StaticDamageCalculator 直接使用动作内的基础伤害值。
// 这是当前阶段的默认实现，后续可以替换成属性驱动公式。
type StaticDamageCalculator struct{}

// NewDefaultCombatResolver 创建默认战斗结算器。
func NewDefaultCombatResolver(calculator DamageCalculator) *DefaultCombatResolver {
	if calculator == nil {
		calculator = StaticDamageCalculator{}
	}
	return &DefaultCombatResolver{calculator: calculator}
}

// SetCalculator 替换默认战斗结算器使用的伤害计算器。
func (r *DefaultCombatResolver) SetCalculator(calculator DamageCalculator) {
	if calculator == nil {
		calculator = StaticDamageCalculator{}
	}
	r.calculator = calculator
}

// Calculate 返回最终伤害。
func (StaticDamageCalculator) Calculate(_ *Scene, action CombatAction, _ *SceneActor, _ *SceneActor) CombatResult {
	if action.BaseDamage < 0 {
		return CombatResult{}
	}
	return CombatResult{
		Damage:  action.BaseDamage,
		Applied: true,
	}
}

// Resolve 执行一次最小战斗结算。
func (r *DefaultCombatResolver) Resolve(scene *Scene, action CombatAction) (CombatResult, bool) {
	if scene == nil {
		return CombatResult{}, false
	}
	attacker := action.Attacker
	target := action.Target
	if attacker == nil {
		attacker = scene.Actor(action.AttackerID)
	}
	if target == nil {
		target = scene.Actor(action.TargetID)
	}
	if attacker == nil || target == nil || !attacker.Alive() || !target.Alive() {
		return CombatResult{}, false
	}

	result := r.calculator.Calculate(scene, action, attacker, target)
	if !result.Applied {
		result.Applied = true
	}
	remaining, died, barrierAbsorbed, absorbed, remainingBarrier, remainingShield := 0, false, 0, 0, 0, 0
	if result.FatalProtected {
		var preventedDamage int
		remaining, died, barrierAbsorbed, absorbed, remainingBarrier, remainingShield, preventedDamage = target.PreviewDamageDetailedWithFloor(result.Damage, result.ShieldPenetrated, 1)
		result.PreventedDamage = preventedDamage
	} else {
		remaining, died, barrierAbsorbed, absorbed, remainingBarrier, remainingShield, _ = target.PreviewDamageDetailedWithFloor(result.Damage, result.ShieldPenetrated, 0)
	}
	result.BarrierAbsorbed = barrierAbsorbed
	result.Absorbed = absorbed
	result.RemainingBarrier = remainingBarrier
	result.RemainingShield = remainingShield
	result.RemainingHealth = remaining
	result.Died = died
	result.BarrierBroken = barrierAbsorbed > 0 && target.Barrier() > 0 && remainingBarrier == 0
	result.ShieldBroken = absorbed > 0 && target.Shield() > 0 && remainingShield == 0
	return result, true
}
