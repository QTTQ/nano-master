package world

import (
	"sort"

	"github.com/QTTQ/nano-master/world/swarm"
)

const swarmCombatEffectID = "swarm_attack"

type swarmCombatDriver struct {
	effectID string
}

// NewSwarmCombatDriver 创建轻量怪群战斗驱动器。
// 它负责在每个 Tick 内把场景玩家投喂给 swarm 纯模型，并在攻击真正成立时复用 Scene 的权威扣血路径。
func NewSwarmCombatDriver() Driver {
	return &swarmCombatDriver{
		effectID: swarmCombatEffectID,
	}
}

// Tick 在场景循环内推进轻量怪群索敌和权威伤害结算。
func (d *swarmCombatDriver) Tick(scene *Scene) {
	if scene == nil {
		return
	}

	sceneTick := uint64(scene.TickCount())

	scene.mu.Lock()
	groupIDs := make([]string, 0, len(scene.swarms))
	for groupID := range scene.swarms {
		groupIDs = append(groupIDs, groupID)
	}
	sort.Strings(groupIDs)

	for _, groupID := range groupIDs {
		group := scene.swarms[groupID]
		if group == nil {
			continue
		}

		snapshot := group.Snapshot()
		previousState := snapshot.BehaviorState
		state := group.UpdateBehavior(swarm.BehaviorInput{
			SceneTick:  sceneTick,
			Candidates: swarmTargetCandidatesLocked(scene, snapshot),
		})
		if state != previousState {
			scene.emitEventLocked(SwarmBehaviorUpdatedEvent{
				GroupID: groupID,
				State:   state,
			})
		}
		if !state.AttackReady || state.CurrentTargetID == "" || snapshot.AttackDamage <= 0 {
			continue
		}
		if !scene.applyAttackLocked(groupID, scene.newSwarmAttackerLocked(snapshot), AttackCommand{
			TargetID: state.CurrentTargetID,
			Kind:     CombatActionSkill,
			EffectID: d.effectID,
			Damage:   snapshot.AttackDamage,
		}) {
			continue
		}
		consumedState := group.ConsumeAttack(sceneTick)
		if consumedState != state {
			scene.emitEventLocked(SwarmBehaviorUpdatedEvent{
				GroupID: groupID,
				State:   consumedState,
			})
		}
	}

	if len(scene.pendingEvents) > 0 {
		scene.flushPendingEventsAfterUnlockLocked()
		return
	}
	scene.mu.Unlock()
}

func swarmTargetCandidatesLocked(scene *Scene, snapshot swarm.GroupSnapshot) []swarm.TargetCandidate {
	if scene == nil || snapshot.AliveCount == 0 {
		return nil
	}

	candidates := make([]swarm.TargetCandidate, 0, len(scene.actors))
	for actorID, actor := range scene.actors {
		if actor == nil || actor.Kind() != ActorKindPlayer || !actor.Alive() {
			continue
		}
		ax, ay := actor.Position()
		distance, ok := swarmActorDistance(snapshot, ax, ay)
		if !ok {
			continue
		}
		candidates = append(candidates, swarm.TargetCandidate{
			ActorID:  actorID,
			Distance: distance,
			Alive:    true,
		})
	}
	return candidates
}

func swarmActorDistance(snapshot swarm.GroupSnapshot, x, y int) (int, bool) {
	best := 0
	found := false

	for _, unit := range snapshot.Units {
		if !unit.Alive {
			continue
		}
		distance := absInt(unit.SpawnPoint.X-x) + absInt(unit.SpawnPoint.Y-y)
		if !found || distance < best {
			best = distance
			found = true
		}
	}

	return best, found
}

func absInt(value int) int {
	if value < 0 {
		return -value
	}
	return value
}
