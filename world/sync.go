package world

import "github.com/QTTQ/nano-master/world/swarm"

// SyncKind 表示统一状态同步流中的消息类别。
// MMO 主线以状态同步为核心，因此事件推送和快照恢复都收敛到同一模型下。
type SyncKind string

const (
	// SyncKindEvent 表示一条增量事件。
	SyncKindEvent SyncKind = "event"
	// SyncKindSnapshot 表示一份场景快照。
	SyncKindSnapshot SyncKind = "snapshot"
)

// SceneEvent 表示场景事件流中的一条版本化事件。
// Version 用于客户端纠偏、断线恢复和后续的顺序检查。
type SceneEvent struct {
	Version uint64
	Event   Event
}

// SwarmRegisteredEvent 表示一个怪群已经注册进场景权威状态。
// 这个事件用于把怪群结构性进入纳入统一版本流，避免快照版本前进但事件窗口没有对应增量。
type SwarmRegisteredEvent struct {
	GroupID string       `json:"groupId"`
	Anchor  *swarm.Point `json:"anchor,omitempty"`
}

// EventType 返回事件类型。
func (SwarmRegisteredEvent) EventType() string {
	return "swarm_registered"
}

// SwarmRemovedEvent 表示一个怪群已经从场景权威状态移除。
// 这个事件用于把怪群结构性离场纳入统一版本流，保证 RecentEventsAfter 与快照版本保持一致。
type SwarmRemovedEvent struct {
	GroupID string       `json:"groupId"`
	Anchor  *swarm.Point `json:"anchor,omitempty"`
}

// EventType 返回事件类型。
func (SwarmRemovedEvent) EventType() string {
	return "swarm_removed"
}

// SwarmBehaviorUpdatedEvent 表示一个怪群的最小行为态已经发生权威变化。
// 这个事件用于把索敌、切目标和攻击冷却推进纳入统一版本流，避免快照行为态变化但事件窗口没有对应增量。
type SwarmBehaviorUpdatedEvent struct {
	GroupID string              `json:"groupId"`
	State   swarm.BehaviorState `json:"state"`
}

// EventType 返回事件类型。
func (SwarmBehaviorUpdatedEvent) EventType() string {
	return "swarm_behavior_updated"
}

// SyncActorState 表示供运行时同步收敛器读取的 Actor 最小状态视图。
// 这里把位置、生命和字段修订号一次性收敛出来，避免上层在场景锁外零散拼装导致读到不一致状态。
type SyncActorState struct {
	ActorID   string             `json:"actorId"`
	Kind      ActorKind          `json:"kind"`
	X         int                `json:"x"`
	Y         int                `json:"y"`
	Health    int                `json:"health"`
	Barrier   int                `json:"barrier,omitempty"`
	Shield    int                `json:"shield,omitempty"`
	MaxHP     int                `json:"maxHP"`
	Alive     bool               `json:"alive"`
	Revisions ActorSyncRevisions `json:"revisions"`
}

// SyncSwarmState 表示供运行时同步收敛器读取的怪群最小摘要视图。
// 这里故意不展开 Units，避免怪潮场景每帧为只读同步路径复制整组单位明细。
type SyncSwarmState struct {
	GroupID       string               `json:"groupId"`
	SpawnPoints   []swarm.Point        `json:"spawnPoints,omitempty"`
	AliveCount    int                  `json:"aliveCount"`
	TotalCount    int                  `json:"totalCount"`
	Behavior      swarm.BehaviorConfig `json:"behavior,omitempty"`
	BehaviorState swarm.BehaviorState  `json:"behaviorState,omitempty"`
	Revisions     SwarmSyncRevisions   `json:"revisions"`
}

// SceneSyncView 表示一次同步轮次内可复用的场景同步视图。
// 同一次事件派发中的所有观察者共享同一份视图，既避免按观察者重复复制和排序全场景对象，
// 也保证同一事件下各观察者读到的是同一个场景快照。
type SceneSyncView struct {
	Actors []SyncActorState
	Swarms []SyncSwarmState
}

// ActorSnapshot 表示快照中的 Actor 状态。
type ActorSnapshot struct {
	ActorID string    `json:"actorId"`
	Kind    ActorKind `json:"kind"`
	X       int       `json:"x"`
	Y       int       `json:"y"`
	Health  int       `json:"health"`
	Barrier int       `json:"barrier,omitempty"`
	Shield  int       `json:"shield,omitempty"`
	MaxHP   int       `json:"maxHP"`
	Alive   bool      `json:"alive"`
}

// SceneSnapshot 表示某个场景在一个版本点上的完整状态。
type SceneSnapshot struct {
	SceneID string                `json:"sceneId"`
	Version uint64                `json:"version"`
	Tick    int64                 `json:"tick"`
	Actors  []ActorSnapshot       `json:"actors"`
	Swarms  []swarm.GroupSnapshot `json:"swarms,omitempty"`
}

// SyncEnvelope 是统一对外状态同步载荷。
// 运行时广播、切图初始同步、重连恢复都可以复用这个模型。
type SyncEnvelope struct {
	Kind      SyncKind       `json:"kind"`
	ZoneID    string         `json:"zoneId,omitempty"`
	SceneID   string         `json:"sceneId"`
	Version   uint64         `json:"version"`
	Tick      int64          `json:"tick,omitempty"`
	EventType string         `json:"eventType,omitempty"`
	Event     interface{}    `json:"event,omitempty"`
	Snapshot  *SceneSnapshot `json:"snapshot,omitempty"`
	// PlayerState 用于附带单个玩家自己的权威补充状态。
	// 典型场景是重连、切图和纠偏时透传施法条、控制态或冷却态这类不适合放进全场景快照的玩家私有数据。
	PlayerState interface{} `json:"playerState,omitempty"`
}

// NewEventEnvelope 把场景事件包装成统一同步载荷。
func NewEventEnvelope(zoneID, sceneID string, tick int64, event SceneEvent) SyncEnvelope {
	return SyncEnvelope{
		Kind:      SyncKindEvent,
		ZoneID:    zoneID,
		SceneID:   sceneID,
		Version:   event.Version,
		Tick:      tick,
		EventType: event.Event.EventType(),
		Event:     event.Event,
	}
}

// NewSnapshotEnvelope 把场景快照包装成统一同步载荷。
func NewSnapshotEnvelope(zoneID string, snapshot SceneSnapshot) SyncEnvelope {
	return SyncEnvelope{
		Kind:     SyncKindSnapshot,
		ZoneID:   zoneID,
		SceneID:  snapshot.SceneID,
		Version:  snapshot.Version,
		Tick:     snapshot.Tick,
		Snapshot: &snapshot,
	}
}
