package runtime

import (
	"fmt"
	"sync"

	"github.com/QTTQ/nano-masterai/world"
	"github.com/QTTQ/nano-masterai/world/swarm"
)

type instanceSceneBlueprint struct {
	nonPlayers []world.ActorSnapshot
	swarms     []swarm.GroupSnapshot
}

type preparedInstanceSceneBlueprint struct {
	nonPlayers []world.ActorSnapshot
	swarms     []*swarm.Group
}

type instanceSceneBlueprintStore struct {
	mu         sync.RWMutex
	blueprints map[string]instanceSceneBlueprint
}

func newInstanceSceneBlueprintStore() instanceSceneBlueprintStore {
	return instanceSceneBlueprintStore{
		blueprints: map[string]instanceSceneBlueprint{},
	}
}

func (s *instanceSceneBlueprintStore) Set(instanceID string, blueprint instanceSceneBlueprint) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.blueprints[instanceID] = cloneInstanceSceneBlueprint(blueprint)
}

func (s *instanceSceneBlueprintStore) Get(instanceID string) instanceSceneBlueprint {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return cloneInstanceSceneBlueprint(s.blueprints[instanceID])
}

func (s *instanceSceneBlueprintStore) Delete(instanceID string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.blueprints, instanceID)
}

func buildInstanceSceneBlueprint(template *world.Scene) instanceSceneBlueprint {
	if template == nil {
		return instanceSceneBlueprint{}
	}

	snapshot := template.Snapshot()
	blueprint := instanceSceneBlueprint{
		nonPlayers: make([]world.ActorSnapshot, 0, len(snapshot.Actors)),
		swarms:     cloneGroupSnapshots(snapshot.Swarms),
	}
	for _, actor := range snapshot.Actors {
		if actor.Kind == world.ActorKindPlayer {
			continue
		}
		blueprint.nonPlayers = append(blueprint.nonPlayers, actor)
	}
	return cloneInstanceSceneBlueprint(blueprint)
}

// applyInstanceSceneBlueprint 把一个实例场景恢复到模板蓝图状态。
// 它会保留玩家 Actor，只重建非玩家 Actor 和模板怪群，用于副本原地重置和 Boss 脱战恢复。
func applyInstanceSceneBlueprint(scene *world.Scene, blueprint instanceSceneBlueprint) error {
	prepared, err := prepareInstanceSceneBlueprint(blueprint)
	if err != nil {
		return err
	}
	return applyPreparedInstanceSceneBlueprint(scene, prepared)
}

func prepareInstanceSceneBlueprint(blueprint instanceSceneBlueprint) (preparedInstanceSceneBlueprint, error) {
	prepared := preparedInstanceSceneBlueprint{
		nonPlayers: cloneActorSnapshots(blueprint.nonPlayers),
		swarms:     make([]*swarm.Group, 0, len(blueprint.swarms)),
	}
	seen := make(map[string]struct{}, len(blueprint.swarms))
	for _, snapshot := range blueprint.swarms {
		if _, duplicated := seen[snapshot.GroupID]; duplicated {
			return preparedInstanceSceneBlueprint{}, fmt.Errorf("duplicate swarm group %s", snapshot.GroupID)
		}
		group, err := swarm.RestoreGroup(snapshot)
		if err != nil {
			return preparedInstanceSceneBlueprint{}, fmt.Errorf("restore swarm group %s: %w", snapshot.GroupID, err)
		}
		seen[snapshot.GroupID] = struct{}{}
		prepared.swarms = append(prepared.swarms, group)
	}
	return prepared, nil
}

func applyPreparedInstanceSceneBlueprint(scene *world.Scene, blueprint preparedInstanceSceneBlueprint) error {
	if scene == nil {
		return nil
	}

	current := scene.Snapshot()
	for _, actor := range current.Actors {
		if actor.Kind == world.ActorKindPlayer {
			continue
		}
		scene.LeaveActor(actor.ActorID)
	}
	for _, group := range current.Swarms {
		scene.RemoveSwarm(group.GroupID)
	}

	for _, actor := range blueprint.nonPlayers {
		switch actor.Kind {
		case world.ActorKindMonster:
			restored := scene.Enter(world.NewMonster(actor.ActorID, actor.X, actor.Y, actor.MaxHP))
			if restored == nil {
				continue
			}
			restored.SetHealth(actor.Health)
			restored.SetShield(actor.Shield)
			restored.SetBarrier(actor.Barrier)
		}
	}
	for _, group := range blueprint.swarms {
		if err := scene.RegisterSwarm(group); err != nil {
			return fmt.Errorf("register swarm group %s: %w", group.Snapshot().GroupID, err)
		}
	}
	return nil
}

// cloneActorSnapshots 复制一份稳定的 Actor 快照切片，避免蓝图状态被外部误改。
func cloneActorSnapshots(src []world.ActorSnapshot) []world.ActorSnapshot {
	if len(src) == 0 {
		return nil
	}
	cloned := make([]world.ActorSnapshot, len(src))
	copy(cloned, src)
	return cloned
}

func cloneGroupSnapshots(src []swarm.GroupSnapshot) []swarm.GroupSnapshot {
	if len(src) == 0 {
		return nil
	}
	cloned := make([]swarm.GroupSnapshot, len(src))
	for i, snapshot := range src {
		cloned[i] = cloneGroupSnapshot(snapshot)
	}
	return cloned
}

func cloneGroupSnapshot(snapshot swarm.GroupSnapshot) swarm.GroupSnapshot {
	cloned := snapshot
	if len(snapshot.SpawnPoints) > 0 {
		cloned.SpawnPoints = append([]swarm.Point(nil), snapshot.SpawnPoints...)
	}
	if len(snapshot.Units) > 0 {
		cloned.Units = append([]swarm.UnitSnapshot(nil), snapshot.Units...)
	}
	return cloned
}

func cloneInstanceSceneBlueprint(src instanceSceneBlueprint) instanceSceneBlueprint {
	return instanceSceneBlueprint{
		nonPlayers: cloneActorSnapshots(src.nonPlayers),
		swarms:     cloneGroupSnapshots(src.swarms),
	}
}
