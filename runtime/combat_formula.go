package runtime

import "github.com/QTTQ/nano-masterai/world"

const (
	// CombatFormulaContextDefault 表示未命中特定战斗上下文时使用的默认公式档。
	CombatFormulaContextDefault = "default"
	// CombatFormulaContextPVP 表示玩家对玩家战斗上下文。
	CombatFormulaContextPVP = "pvp"
	// CombatFormulaContextPVE 表示玩家对怪物或非玩家实体战斗上下文。
	CombatFormulaContextPVE = "pve"
)

// CombatFormulaModifier 定义战斗公式修正挂点。
// 业务可以在这里按技能、场景、玩法模式或特殊规则，对结构化属性桶做最后一层修正。
type CombatFormulaModifier interface {
	ModifyDamageBuckets(scene *world.Scene, action world.CombatAction, attacker, target *world.SceneActor, buckets *CombatFormulaBuckets)
	ModifyHealingBuckets(scene *world.Scene, caster, target *world.SceneActor, buckets *CombatFormulaBuckets)
}

// CombatFormulaProfile 定义一个战斗公式配置档。
// 当前先覆盖 PVP/PVE 最常用的伤害和治疗倍率入口，后续可以继续扩展更多字段。
type CombatFormulaProfile struct {
	FinalDamageRateBonus  int
	DamageTakenRateBonus  int
	DamageReduceRateBonus int
	FinalHealRateBonus    int
	HealTakenRateBonus    int
	HealReduceRateBonus   int
}

// CombatFormulaProfiles 定义一组按上下文切换的公式配置档。
// 当前默认支持 `default`、`pvp` 和 `pve` 三套配置。
type CombatFormulaProfiles struct {
	Default CombatFormulaProfile
	PVP     CombatFormulaProfile
	PVE     CombatFormulaProfile
}

// CombatFormulaModifierFuncs 提供一个轻量的函数式适配器。
// 它让业务可以只实现自己关心的伤害或治疗修正，而不必手写完整接口。
type CombatFormulaModifierFuncs struct {
	Damage  func(scene *world.Scene, action world.CombatAction, attacker, target *world.SceneActor, buckets *CombatFormulaBuckets)
	Healing func(scene *world.Scene, caster, target *world.SceneActor, buckets *CombatFormulaBuckets)
}

// ModifyDamageBuckets 执行伤害桶修正函数。
func (f CombatFormulaModifierFuncs) ModifyDamageBuckets(scene *world.Scene, action world.CombatAction, attacker, target *world.SceneActor, buckets *CombatFormulaBuckets) {
	if f.Damage != nil {
		f.Damage(scene, action, attacker, target, buckets)
	}
}

// ModifyHealingBuckets 执行治疗桶修正函数。
func (f CombatFormulaModifierFuncs) ModifyHealingBuckets(scene *world.Scene, caster, target *world.SceneActor, buckets *CombatFormulaBuckets) {
	if f.Healing != nil {
		f.Healing(scene, caster, target, buckets)
	}
}

// CombatFormulaBuckets 定义一次数值聚合的阶段化输入桶。
// 它把“基础值、来源平面加成、目标平面减免、来源倍率、目标减伤、最终倍率、目标承伤倍率”拆开，
// 让伤害、治疗以及后续更多数值结算都能复用同一条聚合顺序。
type CombatFormulaBuckets struct {
	Base                   int
	SourceFlatBonus        int
	TargetFlatReduction    int
	SourcePercentBonus     int
	TargetPercentReduction int
	FinalPercentBonus      int
	TargetTakenPercent     int
}

// CombatFormulaBreakdown 记录阶段化数值聚合的每一步结果。
// 这个结构既能给测试校验顺序，也能让上层在需要时观察公式链路而不必反向推导。
type CombatFormulaBreakdown struct {
	Base               int
	AfterSourceFlat    int
	AfterTargetFlat    int
	AfterSourcePercent int
	AfterTargetPercent int
	AfterFinalPercent  int
	Final              int
}

// BuildCombatFormulaSnapshot 基于一组数值桶构建可观测的阶段化公式快照。
// 业务可以直接用它生成战报、GM 调试或离线审计所需的数据结构，而不必自己复刻公式顺序。
func BuildCombatFormulaSnapshot(kind string, buckets CombatFormulaBuckets) world.CombatFormulaSnapshot {
	return buildCombatFormulaSnapshot(kind, ResolveCombatFormulaBuckets(buckets))
}

// ResolveCombatFormulaBuckets 按统一阶段顺序聚合一组数值桶。
// 当前顺序为：基础值 -> 来源平面加成 -> 目标平面减免 -> 来源倍率 -> 目标减伤倍率 -> 最终倍率 -> 目标承伤/受疗倍率。
func ResolveCombatFormulaBuckets(buckets CombatFormulaBuckets) CombatFormulaBreakdown {
	breakdown := CombatFormulaBreakdown{
		Base: clampNonNegative(buckets.Base),
	}
	breakdown.AfterSourceFlat = clampNonNegative(breakdown.Base + buckets.SourceFlatBonus)
	breakdown.AfterTargetFlat = clampNonNegative(breakdown.AfterSourceFlat - buckets.TargetFlatReduction)
	breakdown.AfterSourcePercent = applyPercentBonus(breakdown.AfterTargetFlat, buckets.SourcePercentBonus)
	breakdown.AfterTargetPercent = applyPercentReduction(breakdown.AfterSourcePercent, buckets.TargetPercentReduction)
	breakdown.AfterFinalPercent = applyPercentBonus(breakdown.AfterTargetPercent, buckets.FinalPercentBonus)
	breakdown.Final = applyPercentBonus(breakdown.AfterFinalPercent, buckets.TargetTakenPercent)
	return breakdown
}

// runtimeDamageCalculator 把角色属性、装备和 Buff 修正接入默认战斗公式。
// 当前阶段提供确定性的命中、闪避、暴击和抗性扩展点，避免把随机数硬塞进框架底层。
type runtimeDamageCalculator struct {
	runtime *Runtime
}

// Calculate 按当前运行时配置把一次战斗动作解析成最终伤害结果。
// 这里统一串起命中、免疫、公式桶、暴击、格挡、抗性和斩杀等裁定，避免场景层分散维护战斗语义。
func (c runtimeDamageCalculator) Calculate(scene *world.Scene, action world.CombatAction, attacker, target *world.SceneActor) world.CombatResult {
	damage := clampNonNegative(action.BaseDamage)
	result := world.CombatResult{Applied: true}
	if c.runtime == nil || attacker == nil || target == nil {
		result.Damage = damage
		return result
	}

	attackerID := combatStatOwnerID(attacker)
	targetID := combatStatOwnerID(target)

	if c.runtime.dodgePower(targetID) > c.runtime.hitPower(attackerID) {
		result.Missed = true
		return result
	}
	// 免疫层用于表达“这次命中成立，但本阶段不吃伤害”的服务端裁定。
	// 它和闪避不同：闪避表示未命中，免疫表示命中了但被目标状态直接吞掉。
	if target.Kind() == world.ActorKindPlayer && attackerID != targetID && c.runtime.hasReviveProtection(targetID) {
		result.Immune = true
		return result
	}
	if c.runtime.damageImmunePower(targetID) > c.runtime.immuneBreakPower(attackerID) {
		result.Immune = true
		return result
	}

	damageBuckets := CombatFormulaBuckets{
		Base:                   damage,
		SourceFlatBonus:        c.runtime.attackPower(attackerID),
		TargetFlatReduction:    c.runtime.defensePower(targetID),
		SourcePercentBonus:     c.runtime.attackRatePower(attackerID),
		TargetPercentReduction: c.runtime.damageReduceRatePower(targetID),
		FinalPercentBonus:      c.runtime.finalDamageRatePower(attackerID),
		TargetTakenPercent:     c.runtime.damageTakenRatePower(targetID),
	}
	applyDamageProfileToBuckets(c.runtime.resolveCombatFormulaProfile(scene, attacker, target), &damageBuckets)
	c.runtime.modifyDamageBuckets(scene, action, attacker, target, &damageBuckets)
	damageBreakdown := ResolveCombatFormulaBuckets(damageBuckets)
	result.Formula = snapshotPointer(buildCombatFormulaSnapshot("damage", damageBreakdown))
	damage = damageBreakdown.Final
	// 处决层用于表达“目标已进入可斩杀区间，本次命中直接给出致死裁定”。
	// 它先于后续偏斜、暴击、格挡和抗性层，保证 Boss 技能或 PvP 斩杀拥有稳定的服务端权威语义。
	if c.canExecute(attackerID, targetID, target) && damage > 0 {
		result.Executed = true
		result.Damage = target.Health() + target.Shield()
		result.ShieldPenetrated = target.Health()
		return result
	}
	// 完美格挡层表示目标直接把这次命中完整挡下。
	// 它和普通格挡不同：普通格挡只减免一部分伤害，完美格挡会让本次伤害归零并留下独立结果标签。
	if c.runtime.perfectBlockPower(targetID) > c.runtime.blockBreakPower(attackerID) {
		result.PerfectBlocked = true
		return result
	}
	// 偏斜命中属于更差的命中质量，先于暴击判定，避免同一击同时既偏斜又暴击。
	if c.runtime.glancePower(targetID) > c.runtime.precisionPower(attackerID) && damage > 0 {
		result.Glancing = true
		result.GlancingDamage = damage / 2
		damage -= result.GlancingDamage
	}
	if !result.Glancing && c.runtime.critPower(attackerID) > c.runtime.critResistPower(targetID) {
		damage *= 2
		result.Critical = true
	}
	if c.runtime.blockPower(targetID) > c.runtime.blockBreakPower(attackerID) && damage > 0 {
		result.Blocked = true
		result.BlockedDamage = damage / 2
		damage -= result.BlockedDamage
	}

	resistance := clampPercent(c.runtime.resistancePower(targetID))
	if resistance > 0 && damage > 0 {
		result.Mitigated = damage * resistance / 100
		damage -= result.Mitigated
	}
	shieldPierce := clampPercent(c.runtime.shieldPiercePower(attackerID))
	if shieldPierce > 0 && damage > 0 {
		result.ShieldPenetrated = damage * shieldPierce / 100
	}
	result.Damage = damage
	if c.canFatalProtect(attackerID, targetID, target, result) {
		result.FatalProtected = true
	}
	return result
}

func (c runtimeDamageCalculator) canExecute(attackerID string, targetID string, target *world.SceneActor) bool {
	if c.runtime == nil || target == nil {
		return false
	}
	threshold := clampPercent(c.runtime.executeThresholdPower(attackerID))
	if threshold <= 0 {
		return false
	}
	maxHealth := target.MaxHealth()
	if maxHealth <= 0 {
		return false
	}
	if target.Health()*100 > threshold*maxHealth {
		return false
	}
	return c.runtime.executeBreakPower(attackerID) >= c.runtime.executeGuardPower(targetID)
}

func (c runtimeDamageCalculator) canFatalProtect(attackerID string, targetID string, target *world.SceneActor, result world.CombatResult) bool {
	if c.runtime == nil || target == nil || result.Executed || result.Damage <= 0 {
		return false
	}
	_, died, _, _ := target.PreviewDamageLayered(result.Damage, result.ShieldPenetrated)
	if !died {
		return false
	}
	return c.runtime.fatalProtectPower(targetID) > c.runtime.protectBreakPower(attackerID)
}

func (r *Runtime) attackPower(playerID string) int {
	return r.combatStatTotal(playerID, "attack")
}

func (r *Runtime) defensePower(playerID string) int {
	return r.combatStatTotal(playerID, "defense")
}

func (r *Runtime) attackRatePower(playerID string) int {
	return r.combatStatTotal(playerID, "attack_rate")
}

func (r *Runtime) damageReduceRatePower(playerID string) int {
	return r.combatStatTotal(playerID, "damage_reduce_rate")
}

func (r *Runtime) finalDamageRatePower(playerID string) int {
	return r.combatStatTotal(playerID, "final_damage_rate")
}

func (r *Runtime) damageTakenRatePower(playerID string) int {
	return r.combatStatTotal(playerID, "damage_taken_rate")
}

func (r *Runtime) hitPower(playerID string) int {
	return r.combatStatTotal(playerID, "hit")
}

func (r *Runtime) dodgePower(playerID string) int {
	return r.combatStatTotal(playerID, "dodge")
}

func (r *Runtime) critPower(playerID string) int {
	return r.combatStatTotal(playerID, "crit")
}

func (r *Runtime) critResistPower(playerID string) int {
	return r.combatStatTotal(playerID, "crit_resist")
}

func (r *Runtime) glancePower(playerID string) int {
	return r.combatStatTotal(playerID, "glance")
}

func (r *Runtime) precisionPower(playerID string) int {
	return r.combatStatTotal(playerID, "precision")
}

func (r *Runtime) blockPower(playerID string) int {
	return r.combatStatTotal(playerID, "block")
}

func (r *Runtime) perfectBlockPower(playerID string) int {
	return r.combatStatTotal(playerID, "perfect_block")
}

func (r *Runtime) blockBreakPower(playerID string) int {
	return r.combatStatTotal(playerID, "block_break")
}

func (r *Runtime) damageImmunePower(playerID string) int {
	return r.combatStatTotal(playerID, "damage_immune")
}

func (r *Runtime) immuneBreakPower(playerID string) int {
	return r.combatStatTotal(playerID, "immune_break")
}

func (r *Runtime) executeThresholdPower(playerID string) int {
	return r.combatStatTotal(playerID, "execute_threshold")
}

func (r *Runtime) executeBreakPower(playerID string) int {
	return r.combatStatTotal(playerID, "execute_break")
}

func (r *Runtime) executeGuardPower(playerID string) int {
	return r.combatStatTotal(playerID, "execute_guard")
}

func (r *Runtime) fatalProtectPower(playerID string) int {
	return r.combatStatTotal(playerID, "fatal_protect")
}

func (r *Runtime) protectBreakPower(playerID string) int {
	return r.combatStatTotal(playerID, "protect_break")
}

func (r *Runtime) resistancePower(playerID string) int {
	return r.combatStatTotal(playerID, "resistance")
}

func (r *Runtime) shieldPiercePower(playerID string) int {
	return r.combatStatTotal(playerID, "shield_pierce")
}

func (r *Runtime) healPower(playerID string) int {
	return r.combatStatTotal(playerID, "heal_power")
}

func (r *Runtime) healPowerRate(playerID string) int {
	return r.combatStatTotal(playerID, "heal_power_rate")
}

func (r *Runtime) healReduceRate(playerID string) int {
	return r.combatStatTotal(playerID, "heal_reduce_rate")
}

func (r *Runtime) finalHealRate(playerID string) int {
	return r.combatStatTotal(playerID, "final_heal_rate")
}

func (r *Runtime) healTakenRate(playerID string) int {
	return r.combatStatTotal(playerID, "heal_taken_rate")
}

// combatStatTotal 汇总属性、装备和 Buff 对一个战斗字段的总贡献。
// 统一入口能让后续命中、暴击、抗性等公式继续扩展而不复制拼装逻辑。
func (r *Runtime) combatStatTotal(playerID, statID string) int {
	if playerID == "" {
		return 0
	}
	return r.stats.Current(playerID, statID) +
		r.equipment.ModifierTotal(playerID, statID) +
		r.buffs.ModifierTotal(playerID, statID)
}

func clampPercent(value int) int {
	if value < 0 {
		return 0
	}
	if value > 100 {
		return 100
	}
	return value
}

func clampNonNegative(value int) int {
	if value < 0 {
		return 0
	}
	return value
}

func applyPercentBonus(value int, percent int) int {
	if value <= 0 {
		return 0
	}
	if 100+percent <= 0 {
		return 0
	}
	return value * (100 + percent) / 100
}

func applyPercentReduction(value int, percent int) int {
	if value <= 0 {
		return 0
	}
	if 100-percent <= 0 {
		return 0
	}
	return value * (100 - percent) / 100
}

func combatStatOwnerID(actor *world.SceneActor) string {
	if actor == nil {
		return ""
	}
	if actor.PlayerID() != "" {
		return actor.PlayerID()
	}
	return actor.ID()
}

func buildCombatFormulaSnapshot(kind string, breakdown CombatFormulaBreakdown) world.CombatFormulaSnapshot {
	return world.CombatFormulaSnapshot{
		Kind:               kind,
		Base:               breakdown.Base,
		AfterSourceFlat:    breakdown.AfterSourceFlat,
		AfterTargetFlat:    breakdown.AfterTargetFlat,
		AfterSourcePercent: breakdown.AfterSourcePercent,
		AfterTargetPercent: breakdown.AfterTargetPercent,
		AfterFinalPercent:  breakdown.AfterFinalPercent,
		Final:              breakdown.Final,
	}
}

func snapshotPointer(snapshot world.CombatFormulaSnapshot) *world.CombatFormulaSnapshot {
	return &snapshot
}

func applyDamageProfileToBuckets(profile CombatFormulaProfile, buckets *CombatFormulaBuckets) {
	if buckets == nil {
		return
	}
	buckets.TargetPercentReduction += profile.DamageReduceRateBonus
	buckets.FinalPercentBonus += profile.FinalDamageRateBonus
	buckets.TargetTakenPercent += profile.DamageTakenRateBonus
}

func applyHealingProfileToBuckets(profile CombatFormulaProfile, buckets *CombatFormulaBuckets) {
	if buckets == nil {
		return
	}
	buckets.TargetPercentReduction += profile.HealReduceRateBonus
	buckets.FinalPercentBonus += profile.FinalHealRateBonus
	buckets.TargetTakenPercent += profile.HealTakenRateBonus
}

func (r *Runtime) modifyDamageBuckets(scene *world.Scene, action world.CombatAction, attacker, target *world.SceneActor, buckets *CombatFormulaBuckets) {
	for _, modifier := range r.CombatFormulaModifiers() {
		if modifier == nil {
			continue
		}
		modifier.ModifyDamageBuckets(scene, action, attacker, target, buckets)
	}
}

func (r *Runtime) modifyHealingBuckets(scene *world.Scene, caster, target *world.SceneActor, buckets *CombatFormulaBuckets) {
	for _, modifier := range r.CombatFormulaModifiers() {
		if modifier == nil {
			continue
		}
		modifier.ModifyHealingBuckets(scene, caster, target, buckets)
	}
}
