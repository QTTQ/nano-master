package world

import (
	"errors"
	"time"

	"github.com/QTTQ/nano-master/game"
	"github.com/QTTQ/nano-master/player"
)

// ActorTransferState 是跨场景迁移使用的完整运行时状态值。
// 冷却保存为剩余时长而不是源场景 Tick，允许不同 Tick 间隔的场景安全迁移。
type ActorTransferState struct {
	ID                   string
	TemplateID           string
	Kind                 ActorKind
	X                    int
	Y                    int
	SpawnX               int
	SpawnY               int
	Health               int
	MaxHealth            int
	Barrier              int
	Shield               int
	Alive                bool
	Skills               []game.Skill
	Resource             int
	MaxResource          int
	Cooldowns            map[string]time.Duration
	AcceptedSequence     uint64
	AcknowledgedSequence uint64
	player               *player.Context
}

// CaptureActorTransferState 返回 Actor 当前可迁移状态的独立副本。
// 此方法只读取，不会让 Actor 离开源场景。
func (s *Scene) CaptureActorTransferState(actorID string) (ActorTransferState, bool) {
	if s == nil || actorID == "" {
		return ActorTransferState{}, false
	}
	s.commandsMu.Lock()
	defer s.commandsMu.Unlock()
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.captureActorTransferStateLocked(actorID)
}

// EnterActorTransferState 把完整状态放入当前场景。
// 玩家会按目标场景的合法出生点落位；生命、资源、冷却和存活状态保持不变。
func (s *Scene) EnterActorTransferState(state ActorTransferState) (*SceneActor, error) {
	if s == nil || state.ID == "" {
		return nil, errors.New("valid actor transfer state is required")
	}
	s.commandsMu.Lock()
	defer s.commandsMu.Unlock()
	return s.enterActorTransferStateLocked(state, true)
}

// TransferActorTo 把 Actor 从当前场景迁移到目标场景。
// 迁移失败时会把已取出的状态恢复到源场景，避免玩家凭空丢失。
func (s *Scene) TransferActorTo(target *Scene, actorID string) (*SceneActor, error) {
	if s == nil || target == nil || s == target || actorID == "" {
		return nil, errors.New("valid distinct source and target scenes are required")
	}
	state, ok := s.takeActorTransferState(actorID)
	if !ok {
		return nil, errors.New("actor is not in source scene")
	}
	actor, err := target.EnterActorTransferState(state)
	if err == nil {
		return actor, nil
	}
	s.commandsMu.Lock()
	_, _ = s.enterActorTransferStateLocked(state, false)
	s.commandsMu.Unlock()
	return nil, err
}

func (s *Scene) takeActorTransferState(actorID string) (ActorTransferState, bool) {
	s.commandsMu.Lock()
	defer s.commandsMu.Unlock()
	s.mu.Lock()
	state, ok := s.captureActorTransferStateLocked(actorID)
	if !ok {
		s.mu.Unlock()
		return ActorTransferState{}, false
	}
	actor := s.actors[actorID]
	x, y := actor.Position()
	delete(s.actors, actorID)
	delete(s.actorSkills, actorID)
	delete(s.acceptedSequences, actorID)
	delete(s.acknowledgedSequences, actorID)
	s.clearThreatLocked(actorID)
	s.emitEventLocked(ActorLeftEvent{ActorID: actor.ID(), Kind: actor.Kind(), X: x, Y: y})
	s.flushPendingEventsAfterUnlockLocked()
	return state, true
}

func (s *Scene) captureActorTransferStateLocked(actorID string) (ActorTransferState, bool) {
	actor := s.actors[actorID]
	if actor == nil {
		return ActorTransferState{}, false
	}
	x, y := actor.Position()
	spawnX, spawnY := actor.SpawnPosition()
	state := ActorTransferState{
		ID:                   actor.ID(),
		TemplateID:           actor.TemplateID(),
		Kind:                 actor.Kind(),
		X:                    x,
		Y:                    y,
		SpawnX:               spawnX,
		SpawnY:               spawnY,
		Health:               actor.Health(),
		MaxHealth:            actor.MaxHealth(),
		Barrier:              actor.Barrier(),
		Shield:               actor.Shield(),
		Alive:                actor.Alive(),
		AcceptedSequence:     s.acceptedSequences[actorID],
		AcknowledgedSequence: s.acknowledgedSequences[actorID],
		player:               actor.Player(),
	}
	if skills := s.actorSkills[actorID]; skills != nil {
		state.Resource = skills.resource
		state.MaxResource = skills.maxResource
		state.Skills = make([]game.Skill, 0, len(skills.skills))
		for _, skill := range skills.skills {
			state.Skills = append(state.Skills, skill)
		}
		state.Cooldowns = make(map[string]time.Duration, len(skills.cooldownUntil))
		currentTick := s.ticks.Load()
		for skillID, until := range skills.cooldownUntil {
			if remaining := until - currentTick; remaining > 0 {
				state.Cooldowns[skillID] = time.Duration(remaining) * s.interval
			}
		}
	}
	return state, true
}

func (s *Scene) enterActorTransferStateLocked(state ActorTransferState, useTargetSpawn bool) (*SceneActor, error) {
	s.mu.Lock()
	if s.actors[state.ID] != nil {
		s.mu.Unlock()
		return nil, errors.New("actor already exists in target scene")
	}
	actor := newSceneActor(sceneActorConfig{
		id:         state.ID,
		templateID: state.TemplateID,
		kind:       state.Kind,
		player:     state.player,
		x:          state.X,
		y:          state.Y,
		spawnX:     state.SpawnX,
		spawnY:     state.SpawnY,
		maxHP:      state.MaxHealth,
		hp:         state.Health,
		barrier:    state.Barrier,
		shield:     state.Shield,
		alive:      state.Alive,
	})
	if actor.Kind() == ActorKindPlayer {
		s.allocatePlayerEntryLocked(actor, useTargetSpawn)
	}
	if len(state.Skills) > 0 || state.MaxResource > 0 {
		skills := make(map[string]game.Skill, len(state.Skills))
		for _, skill := range state.Skills {
			skills[skill.ID] = skill
		}
		cooldowns := make(map[string]int64, len(state.Cooldowns))
		currentTick := s.ticks.Load()
		for skillID, remaining := range state.Cooldowns {
			if ticks := durationTicks(remaining, s.interval); ticks > 0 {
				cooldowns[skillID] = currentTick + ticks
			}
		}
		s.actorSkills[state.ID] = &actorSkillState{
			skills:        skills,
			resource:      state.Resource,
			maxResource:   state.MaxResource,
			cooldownUntil: cooldowns,
		}
	}
	s.acceptedSequences[state.ID] = state.AcceptedSequence
	s.acknowledgedSequences[state.ID] = state.AcknowledgedSequence
	s.enterActorLocked(actor)
	s.flushPendingEventsAfterUnlockLocked()
	return actor, nil
}

func durationTicks(duration, interval time.Duration) int64 {
	if duration <= 0 || interval <= 0 {
		return 0
	}
	return int64((duration + interval - 1) / interval)
}
