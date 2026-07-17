package runtime

import (
	"github.com/QTTQ/nano-master/world"
	"github.com/QTTQ/nano-master/world/swarm"
)

// ObserverSyncMode 表示观察者同步帧的传输模式。
// 这层协议把增量帧、事件回放和快照纠偏收敛到同一个对外模型里，便于网关和恢复流程统一消费。
type ObserverSyncMode string

// 观察者同步模式常量描述增量、事件回放和快照纠偏三条传输路径。
const (
	ObserverSyncModeDeltaFrame         ObserverSyncMode = "delta_frame"
	ObserverSyncModeEventReplay        ObserverSyncMode = "event_replay"
	ObserverSyncModeSnapshotCorrection ObserverSyncMode = "snapshot_correction"
)

// SceneSyncPressure 表示当前观察者同步收敛面感知到的负载等级。
// 运行时可以基于这个等级调整远距对象广播节奏，客户端也能据此调低边缘表现细节。
type SceneSyncPressure string

// 场景同步压力常量用于调整不同兴趣层的下发节奏。
const (
	SceneSyncPressureNormal   SceneSyncPressure = "normal"
	SceneSyncPressureBusy     SceneSyncPressure = "busy"
	SceneSyncPressureHot      SceneSyncPressure = "hot"
	SceneSyncPressureCritical SceneSyncPressure = "critical"
)

// SceneSyncPressureConfig 描述观察者同步的最小压力判定阈值。
// 当前先用“本帧脏对象数”作为统一口径，后续可以继续叠加待发事件积压或带宽反馈。
type SceneSyncPressureConfig struct {
	BusyDirtyObjectThreshold int `json:"busyDirtyObjectThreshold,omitempty"`
	HotDirtyObjectThreshold  int `json:"hotDirtyObjectThreshold,omitempty"`
}

// InterestLayer 表示观察者当前以哪一层兴趣关系看到目标对象。
// 目标在不同兴趣层之间切换时，客户端可见字段集合可能变化，因此需要单独记录并参与修订号判断。
type InterestLayer string

// 兴趣层常量描述核心、近距和远距对象的同步优先级。
const (
	InterestLayerCore InterestLayer = "core"
	InterestLayerNear InterestLayer = "near"
	InterestLayerFar  InterestLayer = "far"
)

// ObserverSyncHints 表示当前帧附带的同步侧提示信息。
// 这类提示不参与权威裁定，只用于帮助客户端或网关理解当前同步节奏和负载状态。
type ObserverSyncHints struct {
	Pressure       SceneSyncPressure `json:"pressure,omitempty"`
	CoreIntervalMS int               `json:"coreIntervalMs,omitempty"`
	NearIntervalMS int               `json:"nearIntervalMs,omitempty"`
	FarIntervalMS  int               `json:"farIntervalMs,omitempty"`
}

// ObserverObjectRevisions 汇总单个对象在各个字段维度上的修订号。
// 观察者按字段比较修订号后，只重发真正落后的部分，避免无关字段变化触发整对象重复下发。
type ObserverObjectRevisions struct {
	Transform uint64 `json:"transform,omitempty"`
	Vital     uint64 `json:"vital,omitempty"`
	Combat    uint64 `json:"combat,omitempty"`
	Presence  uint64 `json:"presence,omitempty"`
	Swarm     uint64 `json:"swarm,omitempty"`
	Private   uint64 `json:"private,omitempty"`
}

// ObserverObjectView 表示观察者视角下单个对象的最小同步视图。
// 这里先只暴露 Task 3 收敛器判断首帧进入与位置更新所需的最小字段，后续再按兴趣层扩展字段组。
type ObserverObjectView struct {
	ObjectID  string                  `json:"objectId"`
	Kind      world.ActorKind         `json:"kind"`
	Layer     InterestLayer           `json:"layer,omitempty"`
	X         int                     `json:"x"`
	Y         int                     `json:"y"`
	Health    int                     `json:"health,omitempty"`
	Barrier   int                     `json:"barrier,omitempty"`
	Shield    int                     `json:"shield,omitempty"`
	MaxHP     int                     `json:"maxHP,omitempty"`
	Alive     bool                    `json:"alive"`
	Swarm     *ObservedSwarmState     `json:"swarm,omitempty"`
	Revisions ObserverObjectRevisions `json:"revisions,omitempty"`
}

// ObservedSwarmAnchor 表示怪群摘要在观察者同步协议里的离散锚点。
// 这里沿用整数格坐标，便于和现有 Tile/格子地图、AOI 以及 Godot TileMap 直接对齐。
type ObservedSwarmAnchor struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// ObservedSwarmState 表示怪群对外同步时的最小摘要。
// 它只暴露群体锚点、存活数和行为摘要，不展开单体单位位置，避免怪潮场景 payload 膨胀。
type ObservedSwarmState struct {
	GroupID         string               `json:"groupId"`
	Anchor          ObservedSwarmAnchor  `json:"anchor"`
	AliveCount      int                  `json:"aliveCount"`
	TotalCount      int                  `json:"totalCount,omitempty"`
	CurrentTargetID string               `json:"currentTargetId,omitempty"`
	InCombat        bool                 `json:"inCombat,omitempty"`
	AttackReady     bool                 `json:"attackReady,omitempty"`
	NextAttackTick  uint64               `json:"nextAttackTick,omitempty"`
	Behavior        swarm.BehaviorConfig `json:"behavior,omitempty"`
}

// ObserverObjectLeave 表示某个对象已经离开观察者可见集合。
// Leave 只保留稳定 ID，避免为纯删除通知重复携带无效对象快照。
type ObserverObjectLeave struct {
	ObjectID string `json:"objectId"`
}

// ObserverEventView 表示一条已经按观察者视角过滤过的场景事件。
// 事件体先保留 world.Event 原样透传，便于后续 runtime 外发层继续决定序列化策略。
type ObserverEventView struct {
	Version uint64      `json:"version"`
	Type    string      `json:"type"`
	Event   interface{} `json:"event,omitempty"`
}

// ObserverSyncFrame 表示一帧可缓存、可回放的观察者同步载荷。
// 它是后续批量增量同步、断线回放和快照纠偏共用的协议骨架。
type ObserverSyncFrame struct {
	ProtocolVersion int               `json:"protocolVersion"`
	SyncMode        ObserverSyncMode  `json:"syncMode"`
	ZoneID          string            `json:"zoneId,omitempty"`
	SceneID         string            `json:"sceneId"`
	ServerTick      int64             `json:"serverTick,omitempty"`
	Hints           ObserverSyncHints `json:"hints,omitempty"`
	// SceneVersion 记录这帧对应的场景权威版本，便于旧 event-version 确认链路映射到正确的观察者帧。
	SceneVersion     uint64                `json:"sceneVersion,omitempty"`
	FrameVersion     uint64                `json:"frameVersion"`
	BaseVersion      uint64                `json:"baseVersion,omitempty"`
	InterestRevision uint64                `json:"interestRevision,omitempty"`
	Enter            []ObserverObjectView  `json:"enter,omitempty"`
	Leave            []ObserverObjectLeave `json:"leave,omitempty"`
	Updates          []ObserverObjectView  `json:"updates,omitempty"`
	Events           []ObserverEventView   `json:"events,omitempty"`
	// Snapshot 用于窗口 miss 后下发观察者侧的权威纠偏基线。
	// 它让新同步协议在不退回旧 event/snapshot 壳的前提下，也能承载完整场景快照。
	Snapshot *world.SceneSnapshot `json:"snapshot,omitempty"`
	// PlayerState 用于透传单玩家私有态，保证施法条、控制态等不会因为只回放观察者帧而丢失。
	PlayerState interface{} `json:"playerState,omitempty"`
}
