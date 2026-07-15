package world

import (
	"errors"

	"github.com/QTTQ/nano-master/game"
)

// ConfiguredAIDriver 用 game 内容包中的 AI 与技能规则驱动一个场景怪物。
// 它只决定目标和攻击意图；距离、存活状态和伤害结算仍由 Scene 的权威流程处理。
type ConfiguredAIDriver struct {
	actorID string
	ai      game.AI
	skill   game.Skill
}

// NewConfiguredAIDriver 创建一个绑定到指定怪物 Actor 的轻量 AI 驱动器。
func NewConfiguredAIDriver(actorID string, ai game.AI, skill game.Skill) *ConfiguredAIDriver {
	return &ConfiguredAIDriver{actorID: actorID, ai: ai, skill: skill}
}

// NewConfiguredAIDriverFromContent 为指定怪物模板解析 AI 与攻击技能并创建驱动器。
func NewConfiguredAIDriverFromContent(actorID string, content game.Content) (*ConfiguredAIDriver, error) {
	return NewConfiguredAIDriverForMonster(actorID, actorID, content)
}

// NewConfiguredAIDriverForMonster 为唯一运行时实体绑定指定怪物模板的 AI。
func NewConfiguredAIDriverForMonster(actorID, monsterID string, content game.Content) (*ConfiguredAIDriver, error) {
	monster, ok := content.Monster(monsterID)
	if !ok {
		return nil, errors.New("monster content not found")
	}
	ai, ok := content.AI(monster.AIID)
	if !ok {
		return nil, errors.New("monster AI content not found")
	}
	skill, ok := content.Skill(ai.AttackSkillID)
	if !ok {
		return nil, errors.New("AI attack skill content not found")
	}
	return NewConfiguredAIDriver(actorID, ai, skill), nil
}

// Tick 在索敌范围内选择最近存活玩家，并入队一次配置化技能攻击。
func (d *ConfiguredAIDriver) Tick(scene *Scene) {
	if d == nil || scene == nil || d.actorID == "" || d.ai.AggroRange <= 0 || d.skill.ID == "" || d.skill.Damage <= 0 {
		return
	}
	actor := scene.Actor(d.actorID)
	if actor == nil || !actor.Alive() {
		return
	}
	target := scene.FindNearestActor(d.actorID, ActorKindPlayer, d.ai.AggroRange)
	if target == nil {
		return
	}
	scene.EnqueueAttack(d.actorID, AttackCommand{TargetID: target.ID(), Kind: CombatActionSkill, SkillID: d.skill.ID, Damage: d.skill.Damage})
}
