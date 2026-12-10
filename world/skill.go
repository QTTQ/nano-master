package world

import (
	"errors"
	"time"

	"github.com/QTTQ/nano-master/game"
)

// SkillCommand 是进入权威 Tick 的技能释放意图。
// 客户端只选择技能与目标，最终是否合法由场景中的技能状态裁定。
type SkillCommand struct {
	TargetID string
	Skill    game.Skill
}

type actorSkillState struct {
	skills        map[string]game.Skill
	resource      int
	maxResource   int
	cooldownUntil map[string]int64
}

// ConfigureActorSkills 按内容配置 Actor 的技能所有权和初始资源。
func (s *Scene) ConfigureActorSkills(actorID string, skills []game.Skill, maxResource int) error {
	if actorID == "" || maxResource < 0 {
		return errors.New("valid actor skill configuration is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.actors[actorID] == nil {
		return errors.New("skill actor is not in scene")
	}
	configured := make(map[string]game.Skill, len(skills))
	for _, skill := range skills {
		if skill.ID == "" || skill.Damage <= 0 || skill.Range < 0 || skill.ResourceCost < 0 || skill.CooldownMilliseconds < 0 {
			return errors.New("invalid actor skill content")
		}
		if _, duplicated := configured[skill.ID]; duplicated {
			return errors.New("duplicate actor skill")
		}
		configured[skill.ID] = skill
	}
	s.actorSkills[actorID] = &actorSkillState{
		skills:        configured,
		resource:      maxResource,
		maxResource:   maxResource,
		cooldownUntil: map[string]int64{},
	}
	return nil
}

// ActorResource 返回 Actor 当前由权威场景维护的技能资源。
func (s *Scene) ActorResource(actorID string) int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	state := s.actorSkills[actorID]
	if state == nil {
		return 0
	}
	return state.resource
}

// RestoreActorResource 恢复 Actor 的技能资源，并限制在配置上限内。
func (s *Scene) RestoreActorResource(actorID string, amount int) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	state := s.actorSkills[actorID]
	if state == nil || amount <= 0 {
		if state == nil {
			return 0
		}
		return state.resource
	}
	state.resource += amount
	if state.resource > state.maxResource {
		state.resource = state.maxResource
	}
	return state.resource
}

// applySkillLocked 执行一次技能结算，并返回是否真正产生了权威效果。
// 技能未拥有、目标非法、超出射程、冷却中或资源不足时返回 false，
// 供命令观察者区分"行动被拒绝"。
func (s *Scene) applySkillLocked(actorID string, actor *SceneActor, command SkillCommand) bool {
	state := s.actorSkills[actorID]
	target := s.actors[command.TargetID]
	if state == nil || actor == nil || target == nil || !actor.Alive() || !target.Alive() {
		return false
	}
	skill, owned := state.skills[command.Skill.ID]
	if !owned || !sameSkillRule(skill, command.Skill) {
		return false
	}
	if !skillTargetAllowed(actorID, command.TargetID, actor.Kind(), target.Kind(), skill.EffectiveTarget()) {
		return false
	}
	ax, ay := actor.Position()
	tx, ty := target.Position()
	dx, dy := ax-tx, ay-ty
	rangeLimit := skill.EffectiveRange()
	if dx*dx+dy*dy > rangeLimit*rangeLimit {
		return false
	}
	currentTick := s.ticks.Load()
	if currentTick < state.cooldownUntil[skill.ID] || state.resource < skill.ResourceCost {
		return false
	}
	state.resource -= skill.ResourceCost
	if cooldownTicks := skillCooldownTicks(skill, s.interval); cooldownTicks > 0 {
		state.cooldownUntil[skill.ID] = currentTick + cooldownTicks
	}
	return s.applyAttackLocked(actorID, actor, AttackCommand{
		TargetID: command.TargetID,
		Kind:     CombatActionSkill,
		SkillID:  skill.ID,
		Damage:   skill.Damage,
	})
}

func sameSkillRule(left, right game.Skill) bool {
	return left.ID == right.ID && left.Damage == right.Damage && left.EffectiveRange() == right.EffectiveRange() &&
		left.CooldownMilliseconds == right.CooldownMilliseconds && left.ResourceCost == right.ResourceCost &&
		left.EffectiveTarget() == right.EffectiveTarget()
}

func skillTargetAllowed(actorID, targetID string, actorKind, targetKind ActorKind, target game.SkillTarget) bool {
	switch target {
	case game.SkillTargetSelf:
		return actorID == targetID
	case game.SkillTargetAlly:
		return actorID != targetID && actorKind == targetKind
	case game.SkillTargetEnemy:
		return actorKind != targetKind
	default:
		return false
	}
}

func skillCooldownTicks(skill game.Skill, interval time.Duration) int64 {
	if skill.CooldownMilliseconds <= 0 || interval <= 0 {
		return 0
	}
	duration := time.Duration(skill.CooldownMilliseconds) * time.Millisecond
	return int64((duration + interval - 1) / interval)
}
