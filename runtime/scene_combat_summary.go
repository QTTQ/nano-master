package runtime

import (
	"errors"
	"slices"
	"sort"
	"time"

	"github.com/QTTQ/nano-masterai/world"
)

// SceneCombatEvent 表示场景最近战斗流里一条适合客户端、观战和 GM 直接消费的轻量事件。
// 这里刻意只保留稳定且高价值的通用字段，避免把底层战斗细节原样泄漏成难以维护的大而全结构。
type SceneCombatEvent struct {
	Version         uint64            `json:"version"`
	EventType       string            `json:"eventType"`
	ActorID         string            `json:"actorId,omitempty"`
	ActorKind       world.ActorKind   `json:"actorKind,omitempty"`
	SourceID        string            `json:"sourceId,omitempty"`
	SourceKind      world.ActorKind   `json:"sourceKind,omitempty"`
	TargetID        string            `json:"targetId,omitempty"`
	TargetKind      world.ActorKind   `json:"targetKind,omitempty"`
	SkillID         string            `json:"skillId,omitempty"`
	EffectID        string            `json:"effectId,omitempty"`
	Damage          int               `json:"damage,omitempty"`
	Amount          int               `json:"amount,omitempty"`
	RemainingHealth int               `json:"remainingHealth,omitempty"`
	Tags            []world.CombatTag `json:"tags,omitempty"`
	Layer           world.ShieldLayer `json:"layer,omitempty"`
}

// SceneCombatSummary 表示一个场景最近战斗态的最小聚合视图。
// 这个摘要同时服务于团战观战、客户端调试和 GM 排障，因此只统计“最近战斗里真正有用”的最小集合。
type SceneCombatSummary struct {
	ZoneID              string                  `json:"zoneId"`
	SceneID             string                  `json:"sceneId"`
	SceneVersion        uint64                  `json:"sceneVersion"`
	Tick                int64                   `json:"tick"`
	GeneratedAt         time.Time               `json:"generatedAt"`
	EventWindow         world.EventWindowStatus `json:"eventWindow"`
	LatestCombatVersion uint64                  `json:"latestCombatVersion,omitempty"`
	RecentAttackCount   int                     `json:"recentAttackCount"`
	RecentKillCount     int                     `json:"recentKillCount"`
	ActiveCombatants    []string                `json:"activeCombatants,omitempty"`
	RecentEvents        []SceneCombatEvent      `json:"recentEvents,omitempty"`
}

// SceneCombatSummary 返回指定场景最近战斗事件的最小聚合摘要。
// limit 小于等于 0 时表示尽量导出当前窗口里的全部最近战斗事件；大于 0 时仅保留最近 limit 条战斗事件。
func (r *Runtime) SceneCombatSummary(zoneID, sceneID string, limit int) (SceneCombatSummary, error) {
	scene := r.world.Scene(zoneID, sceneID)
	if scene == nil {
		return SceneCombatSummary{}, errors.New("scene not found")
	}

	snapshot := scene.Snapshot()
	status := scene.EventWindowStatus()
	summary := SceneCombatSummary{
		ZoneID:       zoneID,
		SceneID:      sceneID,
		SceneVersion: snapshot.Version,
		Tick:         snapshot.Tick,
		GeneratedAt:  time.Now(),
		EventWindow:  status,
	}

	events, ok := exportSceneCombatEvents(scene, status, limit)
	if !ok || len(events) == 0 {
		return summary, nil
	}

	summary.RecentEvents = events
	summary.LatestCombatVersion = events[len(events)-1].Version

	combatants := make(map[string]struct{}, len(events)*2)
	for _, event := range events {
		switch event.EventType {
		case "actor_attacked":
			summary.RecentAttackCount++
		case "actor_died":
			summary.RecentKillCount++
		}
		if event.ActorID != "" {
			combatants[event.ActorID] = struct{}{}
		}
		if event.SourceID != "" {
			combatants[event.SourceID] = struct{}{}
		}
		if event.TargetID != "" {
			combatants[event.TargetID] = struct{}{}
		}
	}

	if len(combatants) > 0 {
		summary.ActiveCombatants = make([]string, 0, len(combatants))
		for actorID := range combatants {
			summary.ActiveCombatants = append(summary.ActiveCombatants, actorID)
		}
		sort.Strings(summary.ActiveCombatants)
	}
	return summary, nil
}

func exportSceneCombatEvents(scene *world.Scene, status world.EventWindowStatus, limit int) ([]SceneCombatEvent, bool) {
	if scene == nil || status.StoredEvents == 0 {
		return nil, true
	}

	startVersion := uint64(0)
	if status.OldestVersion > 0 {
		startVersion = status.OldestVersion - 1
	}
	recent, ok := scene.RecentEventsAfter(startVersion, 0)
	if !ok || len(recent) == 0 {
		return nil, ok
	}

	events := make([]SceneCombatEvent, 0, len(recent))
	for _, sceneEvent := range recent {
		event, ok := buildSceneCombatEvent(sceneEvent)
		if !ok {
			continue
		}
		events = append(events, event)
	}
	if len(events) == 0 {
		return nil, true
	}
	if limit > 0 && len(events) > limit {
		events = slices.Clone(events[len(events)-limit:])
	}
	return events, true
}

func buildSceneCombatEvent(sceneEvent world.SceneEvent) (SceneCombatEvent, bool) {
	switch event := sceneEvent.Event.(type) {
	case world.ActorCastStartedEvent:
		return SceneCombatEvent{
			Version:    sceneEvent.Version,
			EventType:  event.EventType(),
			SourceID:   event.CasterID,
			SourceKind: event.CasterKind,
			TargetID:   event.TargetID,
			TargetKind: event.TargetKind,
			SkillID:    event.SkillID,
		}, true
	case world.ActorCastInterruptedEvent:
		return SceneCombatEvent{
			Version:    sceneEvent.Version,
			EventType:  event.EventType(),
			SourceID:   event.CasterID,
			SourceKind: event.CasterKind,
			TargetID:   event.TargetID,
			TargetKind: event.TargetKind,
			SkillID:    event.SkillID,
		}, true
	case world.ActorCastCompletedEvent:
		return SceneCombatEvent{
			Version:    sceneEvent.Version,
			EventType:  event.EventType(),
			SourceID:   event.CasterID,
			SourceKind: event.CasterKind,
			TargetID:   event.TargetID,
			TargetKind: event.TargetKind,
			SkillID:    event.SkillID,
		}, true
	case world.ActorAttackedEvent:
		return SceneCombatEvent{
			Version:         sceneEvent.Version,
			EventType:       event.EventType(),
			SourceID:        event.AttackerID,
			SourceKind:      event.AttackerKind,
			TargetID:        event.TargetID,
			TargetKind:      event.TargetKind,
			SkillID:         event.SkillID,
			EffectID:        event.EffectID,
			Damage:          event.Damage,
			RemainingHealth: event.RemainingHealth,
			Tags:            slices.Clone(event.Tags),
		}, true
	case world.ActorHealedEvent:
		return SceneCombatEvent{
			Version:         sceneEvent.Version,
			EventType:       event.EventType(),
			SourceID:        event.CasterID,
			SourceKind:      event.CasterKind,
			TargetID:        event.TargetID,
			TargetKind:      event.TargetKind,
			EffectID:        event.EffectID,
			Amount:          event.Amount,
			RemainingHealth: event.RemainingHealth,
		}, true
	case world.ActorShieldedEvent:
		return SceneCombatEvent{
			Version:    sceneEvent.Version,
			EventType:  event.EventType(),
			SourceID:   event.CasterID,
			SourceKind: event.CasterKind,
			TargetID:   event.TargetID,
			TargetKind: event.TargetKind,
			EffectID:   event.EffectID,
			Amount:     event.Amount,
			Layer:      event.Layer,
		}, true
	case world.ActorDiedEvent:
		return SceneCombatEvent{
			Version:   sceneEvent.Version,
			EventType: event.EventType(),
			ActorID:   event.ActorID,
			ActorKind: event.Kind,
		}, true
	case world.ActorRevivedEvent:
		return SceneCombatEvent{
			Version:         sceneEvent.Version,
			EventType:       event.EventType(),
			ActorID:         event.ActorID,
			ActorKind:       event.Kind,
			RemainingHealth: event.Health,
		}, true
	default:
		return SceneCombatEvent{}, false
	}
}
