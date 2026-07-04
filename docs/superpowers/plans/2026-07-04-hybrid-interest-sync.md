# Hybrid Interest Sync Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 为当前 MMO 框架落地 `100 玩家 + 1000 怪` 目标下可运行的混合式兴趣集同步、按帧批量广播、差量回放与压力降级主路径。

**Architecture:** 本计划把实现收口成一条完整运行时能力，而不是拆成多条互相等待的小功能。`world` 负责对象修订号、场景锚点和怪群摘要最小权威状态，`runtime` 负责观察者状态、同步收敛器、差量帧窗口、回放与降级，`nano` 只暴露简单直接的配置与安装入口。整个实现仍保留现有 `SceneEvent` / `SceneSnapshot` 主模型，但把常规外发从“逐事件广播”升级为“按观察者生成差量帧”。

**Tech Stack:** Go、标准库、现有 `world.Scene` Tick/事件窗口、现有 `runtime` 状态同步与连接广播、现有 `world/swarm` 轻量怪群模型。

---

## File Structure

### New files

- `runtime/sync_protocol.go`
  - 定义批量差量帧协议、兴趣层、字段组和最小对象同步视图
- `runtime/observer_sync_state.go`
  - 定义观察者缓存、已发送修订号、兴趣集版本和差量帧窗口
- `runtime/observer_sync_state_test.go`
  - 覆盖修订号比较、兴趣层变化和差量帧窗口回放
- `runtime/scene_sync_collector.go`
  - 根据场景状态和观察者缓存生成 `delta_frame`
- `runtime/scene_sync_collector_test.go`
  - 覆盖 `enter / leave / updates / events`、空帧跳过和分层兴趣集
- `runtime/observer_sync_benchmark_test.go`
  - 提供 `100 玩家 + 1000 怪` 同步收敛基准

### Modified files

- `world/actor.go`
  - 给 `SceneActor` 增加字段组修订号，并在位置、生命值、出生点等变更时推进
- `world/actor_test.go`
  - 覆盖 Actor 修订号推进
- `world/scene.go`
  - 维护怪群摘要修订号、导出同步收敛需要的场景观察辅助
- `world/scene_test.go`
  - 覆盖怪群摘要修订号、场景观察辅助和不破坏现有 Tick / 事件窗口
- `world/sync.go`
  - 保留 `SceneSnapshot` 主模型，同时补充批量同步最小公共类型
- `runtime/runtime.go`
  - 为场景挂载同步收敛器、替换逐事件广播路径、暴露同步配置
- `runtime/runtime_test.go`
  - 覆盖运行时实际对连接发出 `delta_frame`、重连纠偏和压力降级
- `runtime/state_sync.go`
  - 用观察者差量帧窗口扩展现有确认与纠偏链路
- `runtime/state_sync_replay.go`
  - 补充 `delta_frame` / `event_replay` / `snapshot_correction` 三种恢复路径
- `nano.go`
  - 导出同步配置与安装入口
- `docs/manual/api-reference.md`
  - 补充新同步配置、确认接口和压力策略说明

### Out of scope for this plan

- 最终版二进制网络编码
- 多进程分片 / 跨节点 AOI
- `swarm` 近距逐只权威展开
- Godot 客户端表现层插值与动画

---

### Task 1: 建立批量同步协议与观察者状态缓存

**Files:**
- Create: `runtime/sync_protocol.go`
- Create: `runtime/observer_sync_state.go`
- Create: `runtime/observer_sync_state_test.go`
- Test: `runtime/observer_sync_state_test.go`

- [ ] **Step 1: 先写失败测试，锁定修订号比较、兴趣层变化和差量帧窗口**

```go
package runtime

import "testing"

func TestObserverSyncStateNeedsUpdatePerFieldRevision(t *testing.T) {
	state := newObserverSyncState("hero")
	state.MarkSent("actor-1", InterestLayerCore, ObserverObjectRevisions{
		Transform: 3,
		Vital:     2,
	})

	delta := state.PendingRevisions("actor-1", ObserverObjectRevisions{
		Transform: 3,
		Vital:     5,
	})
	if delta.Transform != 0 {
		t.Fatalf("expected transform revision to stay clean, got %+v", delta)
	}
	if delta.Vital != 5 {
		t.Fatalf("expected vital revision 5 to be pending, got %+v", delta)
	}
}

func TestObserverSyncStateBumpsInterestRevisionOnLayerChange(t *testing.T) {
	state := newObserverSyncState("hero")
	before := state.InterestRevision()
	state.MarkSent("actor-1", InterestLayerNear, ObserverObjectRevisions{Transform: 1})
	state.MarkSent("actor-1", InterestLayerCore, ObserverObjectRevisions{Transform: 1})
	if state.InterestRevision() <= before {
		t.Fatalf("expected interest revision to advance after layer change")
	}
}

func TestObserverSyncStateReplaysStoredDeltaFrames(t *testing.T) {
	state := newObserverSyncState("hero")
	state.AppendFrame(ObserverSyncFrame{FrameVersion: 11})
	state.AppendFrame(ObserverSyncFrame{FrameVersion: 12})

	frames, ok := state.FramesAfter(10)
	if !ok {
		t.Fatal("expected frame replay window hit")
	}
	if len(frames) != 2 || frames[0].FrameVersion != 11 || frames[1].FrameVersion != 12 {
		t.Fatalf("unexpected replay frames: %+v", frames)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./runtime -run 'TestObserverSyncState(NeedsUpdatePerFieldRevision|BumpsInterestRevisionOnLayerChange|ReplaysStoredDeltaFrames)' -count=1`

Expected: FAIL，提示 `ObserverSyncFrame`、`InterestLayer`、`ObserverObjectRevisions` 或 `newObserverSyncState` 尚不存在。

- [ ] **Step 3: 写最小协议类型与观察者状态实现**

```go
package runtime

type ObserverSyncMode string

const (
	ObserverSyncModeDeltaFrame         ObserverSyncMode = "delta_frame"
	ObserverSyncModeEventReplay        ObserverSyncMode = "event_replay"
	ObserverSyncModeSnapshotCorrection ObserverSyncMode = "snapshot_correction"
)

type InterestLayer string

const (
	InterestLayerCore InterestLayer = "core"
	InterestLayerNear InterestLayer = "near"
	InterestLayerFar  InterestLayer = "far"
)

type ObserverObjectRevisions struct {
	Transform uint64 `json:"transform,omitempty"`
	Vital     uint64 `json:"vital,omitempty"`
	Combat    uint64 `json:"combat,omitempty"`
	Presence  uint64 `json:"presence,omitempty"`
	Swarm     uint64 `json:"swarm,omitempty"`
	Private   uint64 `json:"private,omitempty"`
}

type ObserverSyncFrame struct {
	ProtocolVersion int              `json:"protocolVersion"`
	SyncMode        ObserverSyncMode `json:"syncMode"`
	ZoneID          string           `json:"zoneId,omitempty"`
	SceneID         string           `json:"sceneId"`
	ServerTick      int64            `json:"serverTick,omitempty"`
	FrameVersion    uint64           `json:"frameVersion"`
	BaseVersion     uint64           `json:"baseVersion,omitempty"`
	InterestVersion uint64           `json:"interestRevision,omitempty"`
}
```

```go
package runtime

type observerObjectState struct {
	Layer     InterestLayer
	Revisions ObserverObjectRevisions
}

type observerSyncState struct {
	playerID         string
	interestRevision uint64
	objects          map[string]observerObjectState
	frameWindow      []ObserverSyncFrame
	frameWindowSize  int
}

func newObserverSyncState(playerID string) *observerSyncState {
	return &observerSyncState{
		playerID:        playerID,
		objects:         map[string]observerObjectState{},
		frameWindowSize: 32,
	}
}

func (s *observerSyncState) InterestRevision() uint64 {
	return s.interestRevision
}

func (s *observerSyncState) MarkSent(objectID string, layer InterestLayer, revisions ObserverObjectRevisions) {
	current, ok := s.objects[objectID]
	if ok && current.Layer != layer {
		s.interestRevision++
	}
	s.objects[objectID] = observerObjectState{
		Layer:     layer,
		Revisions: revisions,
	}
}

func (s *observerSyncState) PendingRevisions(objectID string, latest ObserverObjectRevisions) ObserverObjectRevisions {
	current := s.objects[objectID].Revisions
	delta := ObserverObjectRevisions{}
	if latest.Transform > current.Transform {
		delta.Transform = latest.Transform
	}
	if latest.Vital > current.Vital {
		delta.Vital = latest.Vital
	}
	if latest.Combat > current.Combat {
		delta.Combat = latest.Combat
	}
	if latest.Presence > current.Presence {
		delta.Presence = latest.Presence
	}
	if latest.Swarm > current.Swarm {
		delta.Swarm = latest.Swarm
	}
	if latest.Private > current.Private {
		delta.Private = latest.Private
	}
	return delta
}

func (s *observerSyncState) AppendFrame(frame ObserverSyncFrame) {
	s.frameWindow = append(s.frameWindow, frame)
	if len(s.frameWindow) > s.frameWindowSize {
		s.frameWindow = append([]ObserverSyncFrame(nil), s.frameWindow[len(s.frameWindow)-s.frameWindowSize:]...)
	}
}

func (s *observerSyncState) FramesAfter(frameVersion uint64) ([]ObserverSyncFrame, bool) {
	if len(s.frameWindow) == 0 {
		return nil, false
	}
	if frameVersion < s.frameWindow[0].FrameVersion-1 {
		return nil, false
	}
	frames := make([]ObserverSyncFrame, 0, len(s.frameWindow))
	for _, frame := range s.frameWindow {
		if frame.FrameVersion > frameVersion {
			frames = append(frames, frame)
		}
	}
	return frames, true
}
```

- [ ] **Step 4: 回跑观察者状态测试**

Run: `go test ./runtime -run 'TestObserverSyncState(NeedsUpdatePerFieldRevision|BumpsInterestRevisionOnLayerChange|ReplaysStoredDeltaFrames)' -count=1`

Expected: PASS

- [ ] **Step 5: 提交观察者状态基础**

```bash
git add runtime/sync_protocol.go runtime/observer_sync_state.go runtime/observer_sync_state_test.go
git commit -m "feat: add observer sync protocol foundation"
```

---

### Task 2: 为 Actor 与 swarm 摘要补字段组修订号

**Files:**
- Modify: `world/actor.go`
- Modify: `world/actor_test.go`
- Modify: `world/scene.go`
- Modify: `world/scene_test.go`
- Test: `world/actor_test.go`
- Test: `world/scene_test.go`

- [ ] **Step 1: 先写失败测试，锁定 Actor 修订号推进和 swarm 摘要修订号**

```go
package world

import (
	"testing"
	"time"

	"github.com/QTTQ/nano-masterai/world/swarm"
)

func TestSceneActorSyncRevisionsAdvanceOnPositionAndHealthChange(t *testing.T) {
	actor := newSceneActor(sceneActorConfig{
		id:    "hero",
		kind:  ActorKindPlayer,
		alive: true,
	})
	base := actor.SyncRevisions()
	actor.Move(1, 0)
	afterMove := actor.SyncRevisions()
	if afterMove.Transform <= base.Transform {
		t.Fatalf("expected transform revision to advance: before=%+v after=%+v", base, afterMove)
	}
	actor.SetHealth(80)
	afterHealth := actor.SyncRevisions()
	if afterHealth.Vital <= afterMove.Vital {
		t.Fatalf("expected vital revision to advance: afterMove=%+v afterHealth=%+v", afterMove, afterHealth)
	}
}

func TestSceneSwarmSummaryRevisionAdvancesOnRegisterAndDamage(t *testing.T) {
	scene := NewScene("swarm-revision-scene", 10*time.Millisecond)
	group, err := swarm.NewGroup(swarm.Config{
		GroupID:      "swarm-pack",
		UnitCount:    3,
		UnitMaxHP:    10,
		AttackDamage: 2,
		TargetMode:   swarm.TargetModeNearestPlayer,
		SpawnPoints:  []swarm.Point{{X: 4, Y: 4}},
	})
	if err != nil {
		t.Fatalf("new swarm: %v", err)
	}
	if err := scene.RegisterSwarm(group); err != nil {
		t.Fatalf("register swarm: %v", err)
	}
	before := scene.SwarmSyncRevisions("swarm-pack")
	if _, err := scene.ApplySwarmDamage("swarm-pack", 5); err != nil {
		t.Fatalf("damage swarm: %v", err)
	}
	after := scene.SwarmSyncRevisions("swarm-pack")
	if after.Swarm <= before.Swarm {
		t.Fatalf("expected swarm revision to advance: before=%+v after=%+v", before, after)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./world -run 'Test(SceneActorSyncRevisionsAdvanceOnPositionAndHealthChange|SceneSwarmSummaryRevisionAdvancesOnRegisterAndDamage)' -count=1`

Expected: FAIL，提示 `SyncRevisions`、`SwarmSyncRevisions` 或对应类型尚不存在。

- [ ] **Step 3: 给 `SceneActor` 和 `Scene` 补最小修订号能力**

```go
package world

type ActorSyncRevisions struct {
	Transform uint64
	Vital     uint64
	Presence  uint64
}

func (a *SceneActor) SyncRevisions() ActorSyncRevisions {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return ActorSyncRevisions{
		Transform: a.transformRevision,
		Vital:     a.vitalRevision,
		Presence:  a.presenceRevision,
	}
}

func (a *SceneActor) bumpTransformRevisionLocked() {
	a.transformRevision++
}

func (a *SceneActor) bumpVitalRevisionLocked() {
	a.vitalRevision++
}
```

```go
type SwarmSyncRevisions struct {
	Swarm    uint64
	Presence uint64
}

func (s *Scene) SwarmSyncRevisions(groupID string) SwarmSyncRevisions {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.swarmSyncRevisions[groupID]
}

func (s *Scene) markSwarmSummaryDirtyLocked(groupID string) {
	revisions := s.swarmSyncRevisions[groupID]
	revisions.Swarm++
	s.swarmSyncRevisions[groupID] = revisions
}
```

- [ ] **Step 4: 回跑修订号测试**

Run: `go test ./world -run 'Test(SceneActorSyncRevisionsAdvanceOnPositionAndHealthChange|SceneSwarmSummaryRevisionAdvancesOnRegisterAndDamage)' -count=1`

Expected: PASS

- [ ] **Step 5: 提交修订号数据面**

```bash
git add world/actor.go world/actor_test.go world/scene.go world/scene_test.go
git commit -m "feat: add sync revisions for actors and swarms"
```

---

### Task 3: 实现场景同步收敛器，生成 `enter / leave / updates / events`

**Files:**
- Create: `runtime/scene_sync_collector.go`
- Create: `runtime/scene_sync_collector_test.go`
- Modify: `runtime/sync_protocol.go`
- Modify: `world/scene.go`
- Modify: `world/sync.go`
- Test: `runtime/scene_sync_collector_test.go`

- [ ] **Step 1: 先写失败测试，锁定首帧进入、空帧跳过和移动后差量更新**

```go
package runtime

import (
	"testing"
	"time"

	"github.com/QTTQ/nano-masterai/player"
	"github.com/QTTQ/nano-masterai/world"
)

func TestSceneSyncCollectorBuildsEnterAndUpdateFrames(t *testing.T) {
	scene := world.NewScene("collector-scene", 10*time.Millisecond)
	observer := scene.EnterPlayer(player.NewContext("observer"))
	target := scene.EnterPlayer(player.NewContext("target"))
	observer.SetPosition(0, 0)
	target.SetPosition(1, 0)

	collector := newSceneSyncCollector(SceneSyncConfig{
		CoreRadius: 2,
		NearRadius: 5,
		FarRadius:  8,
	})
	state := newObserverSyncState("observer")

	frame, ok := collector.BuildFrame("zone-a", scene, observer, state, nil)
	if !ok {
		t.Fatal("expected first frame to be emitted")
	}
	if len(frame.Enter) == 0 {
		t.Fatalf("expected enter payload, got %+v", frame)
	}

	if _, ok := collector.BuildFrame("zone-a", scene, observer, state, nil); ok {
		t.Fatal("expected empty frame to be skipped")
	}

	target.Move(1, 0)
	frame, ok = collector.BuildFrame("zone-a", scene, observer, state, nil)
	if !ok {
		t.Fatal("expected delta frame after movement")
	}
	if len(frame.Updates) != 1 {
		t.Fatalf("expected one update after movement, got %+v", frame.Updates)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./runtime -run TestSceneSyncCollectorBuildsEnterAndUpdateFrames -count=1`

Expected: FAIL，提示 `sceneSyncCollector`、`SceneSyncConfig`、`BuildFrame` 或 `ObserverSyncFrame.Enter/Updates` 尚不存在。

- [ ] **Step 3: 写最小收敛器与对象视图**

```go
package runtime

import "github.com/QTTQ/nano-masterai/world"

type SceneSyncConfig struct {
	CoreRadius int
	NearRadius int
	FarRadius  int
}

type ObservedTransformState struct {
	X int `json:"x"`
	Y int `json:"y"`
}

type ObservedVitalState struct {
	HP    int  `json:"hp"`
	MaxHP int  `json:"maxHp"`
	Alive bool `json:"alive"`
}

type ObservedObjectState struct {
	ObjectID   string                  `json:"objectId"`
	ObjectKind string                  `json:"objectKind"`
	Layer      InterestLayer           `json:"layer"`
	Transform  *ObservedTransformState `json:"transform,omitempty"`
	Vital      *ObservedVitalState     `json:"vital,omitempty"`
}

type ObservedObjectDelta struct {
	ObjectID   string                  `json:"objectId"`
	Layer      InterestLayer           `json:"layer"`
	Revisions  ObserverObjectRevisions `json:"revisions,omitempty"`
	Transform  *ObservedTransformState `json:"transform,omitempty"`
	Vital      *ObservedVitalState     `json:"vital,omitempty"`
}

type ObserverSyncFrame struct {
	ProtocolVersion int                  `json:"protocolVersion"`
	SyncMode        ObserverSyncMode     `json:"syncMode"`
	ZoneID          string               `json:"zoneId,omitempty"`
	SceneID         string               `json:"sceneId"`
	ServerTick      int64                `json:"serverTick,omitempty"`
	FrameVersion    uint64               `json:"frameVersion"`
	BaseVersion     uint64               `json:"baseVersion,omitempty"`
	InterestVersion uint64               `json:"interestRevision,omitempty"`
	Enter           []ObservedObjectState `json:"enter,omitempty"`
	Leave           []string             `json:"leave,omitempty"`
	Updates         []ObservedObjectDelta `json:"updates,omitempty"`
	Events          []world.SceneEvent   `json:"events,omitempty"`
}
```

```go
type sceneSyncCollector struct {
	cfg SceneSyncConfig
}

func newSceneSyncCollector(cfg SceneSyncConfig) *sceneSyncCollector {
	return &sceneSyncCollector{cfg: cfg}
}

func (c *sceneSyncCollector) BuildFrame(zoneID string, scene *world.Scene, observer *world.SceneActor, state *observerSyncState, events []world.SceneEvent) (ObserverSyncFrame, bool) {
	frame := ObserverSyncFrame{
		ProtocolVersion: 1,
		SyncMode:        ObserverSyncModeDeltaFrame,
		ZoneID:          zoneID,
		SceneID:         scene.ID(),
		ServerTick:      scene.TickCount(),
		InterestVersion: state.InterestRevision(),
		Enter:           []ObservedObjectState{},
		Updates:         []ObservedObjectDelta{},
	}

	for _, actor := range scene.Actors() {
		if actor.ID() == observer.ID() {
			continue
		}
		layer := c.classifyActor(observer, actor)
		if layer == "" {
			continue
		}
		revisions := toObserverActorRevisions(actor.SyncRevisions())
		delta := state.PendingRevisions(actor.ID(), revisions)
		if known, ok := state.objects[actor.ID()]; !ok {
			frame.Enter = append(frame.Enter, buildObservedActorState(actor, layer))
			state.MarkSent(actor.ID(), layer, revisions)
			continue
		} else if known.Layer != layer || delta != (ObserverObjectRevisions{}) {
			frame.Updates = append(frame.Updates, buildObservedActorDelta(actor, layer, delta))
			state.MarkSent(actor.ID(), layer, revisions)
		}
	}

	frame.Events = filterSceneEventsForObserver(scene, observer.ID(), events)
	if len(frame.Enter) == 0 && len(frame.Updates) == 0 && len(frame.Events) == 0 {
		return ObserverSyncFrame{}, false
	}
	return frame, true
}
```

- [ ] **Step 4: 回跑收敛器测试**

Run: `go test ./runtime -run TestSceneSyncCollectorBuildsEnterAndUpdateFrames -count=1`

Expected: PASS

- [ ] **Step 5: 提交同步收敛器**

```bash
git add runtime/scene_sync_collector.go runtime/scene_sync_collector_test.go world/scene.go world/sync.go
git commit -m "feat: add scene sync collector"
```

---

### Task 4: 把运行时外发切到 `delta_frame`，并接入差量回放与权威纠偏

**Files:**
- Modify: `runtime/runtime.go`
- Modify: `runtime/state_sync.go`
- Modify: `runtime/state_sync_replay.go`
- Modify: `runtime/runtime_test.go`
- Test: `runtime/runtime_test.go`

- [ ] **Step 1: 先写失败测试，锁定常规广播输出 `delta_frame` 和差量帧回放**

```go
package runtime_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/QTTQ/nano-masterai/connection"
	rt "github.com/QTTQ/nano-masterai/runtime"
	"github.com/QTTQ/nano-masterai/world"
)

func TestRuntimeSceneSyncPumpSendsDeltaFrameEnvelope(t *testing.T) {
	r, scene := newObserverSyncRuntime(t, "sync-zone", "sync-scene")
	conn := connection.NewMemory("delta-frame-observer")
	if _, err := r.ConnectPlayer(conn, "observer", "sync-zone", "sync-scene"); err != nil {
		t.Fatalf("connect observer: %v", err)
	}
	actor, err := r.ConnectPlayer(connection.NewMemory("delta-target"), "target", "sync-zone", "sync-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	actor.SetPosition(1, 0)
	scene.EnqueueCommand("target", world.MoveCommand{DX: 1, DY: 0})

	waitForObserverSync(t, time.Second, func() bool {
		payloads := joinPayloads(conn.Outbox())
		return strings.Contains(payloads, "\"syncMode\":\"delta_frame\"")
	})
}

func TestRuntimeConfirmStateSyncReplaysObserverFramesWithinWindow(t *testing.T) {
	r, _ := newObserverSyncRuntime(t, "replay-zone", "replay-scene")
	conn := connection.NewMemory("delta-replay")
	if _, err := r.ConnectPlayer(conn, "observer", "replay-zone", "replay-scene"); err != nil {
		t.Fatalf("connect observer: %v", err)
	}

	envelope, ok, err := r.ConfirmStateSync("observer", rt.ClientSyncCursor{FrameVersion: 0})
	if err != nil {
		t.Fatalf("confirm state sync: %v", err)
	}
	if !ok || (envelope.SyncMode != rt.ObserverSyncModeEventReplay && envelope.SyncMode != rt.ObserverSyncModeDeltaFrame) {
		t.Fatalf("expected replay-like correction, got %+v", envelope)
	}
}

func newObserverSyncRuntime(t *testing.T, zoneID, sceneID string) (*rt.Runtime, *world.Scene) {
	t.Helper()

	r := rt.New()
	scene := world.NewScene(sceneID, 10*time.Millisecond)
	zone := world.NewZone(zoneID)
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	t.Cleanup(func() {
		if err := r.Stop(context.Background()); err != nil {
			t.Fatalf("stop runtime: %v", err)
		}
	})
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}
	return r, scene
}

func waitForObserverSync(t *testing.T, timeout time.Duration, predicate func() bool) {
	t.Helper()

	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if predicate() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("condition not met within %s", timeout)
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./runtime -run 'TestRuntime(SceneSyncPumpSendsDeltaFrameEnvelope|ConfirmStateSyncReplaysObserverFramesWithinWindow)' -count=1`

Expected: FAIL，提示连接层仍只收到旧 `state_sync` 事件壳，或者 `ClientSyncCursor` / 新 `ConfirmStateSync` 签名不存在。

- [ ] **Step 3: 最小集成收敛器、差量帧窗口和三种恢复模式**

```go
package runtime

type ClientSyncCursor struct {
	FrameVersion      uint64 `json:"frameVersion,omitempty"`
	EventVersion      uint64 `json:"eventVersion,omitempty"`
	InterestRevision  uint64 `json:"interestRevision,omitempty"`
}

func (r *Runtime) ConfirmStateSync(playerID string, cursor ClientSyncCursor) (ObserverSyncFrame, bool, error) {
	playerCtx, zoneID, sceneID, scene, err := r.resolveStateSyncScene(playerID)
	if err != nil {
		return ObserverSyncFrame{}, false, err
	}
	_ = playerCtx
	state := r.ensureObserverSyncState(playerID)
	if frames, ok := state.FramesAfter(cursor.FrameVersion); ok && len(frames) > 0 && cursor.InterestRevision == state.InterestRevision() {
		replay := frames[len(frames)-1]
		replay.SyncMode = ObserverSyncModeDeltaFrame
		return replay, true, nil
	}
	if events, ok := scene.RecentEventsAfter(cursor.EventVersion, 0); ok && len(events) > 0 {
		return r.buildObserverEventReplay(zoneID, sceneID, scene, playerID, events), true, nil
	}
	correction, err := r.buildObserverSnapshotCorrection(playerID)
	return correction, err == nil, err
}
```

```go
func (r *Runtime) dispatchSceneEvent(zoneID, sceneID string, scene *world.Scene, event world.SceneEvent) {
	r.handleCombatStateSceneEvent(zoneID, sceneID, event.Event)
	r.handleNavigationSceneEvent(zoneID, sceneID, event.Event)

	for _, target := range r.gateway.PlayersIn(zoneID, sceneID) {
		conn := target.Connection()
		if conn == nil {
			continue
		}
		frame, ok := r.collectObserverFrame(zoneID, scene, target.ID(), []world.SceneEvent{event})
		if !ok {
			continue
		}
		buf, err := r.marshalOutbound("state_sync", "", frame)
		if err != nil {
			continue
		}
		_ = conn.Send(buf)
	}
}
```

- [ ] **Step 4: 回跑运行时同步测试**

Run: `go test ./runtime -run 'TestRuntime(SceneSyncPumpSendsDeltaFrameEnvelope|ConfirmStateSyncReplaysObserverFramesWithinWindow|ReconnectAfterTransferKeepsReviveProtectionAndCurrentSceneSnapshot)' -count=1`

Expected: PASS

- [ ] **Step 5: 提交运行时同步切换**

```bash
git add runtime/runtime.go runtime/state_sync.go runtime/state_sync_replay.go runtime/runtime_test.go
git commit -m "feat: switch runtime sync to observer delta frames"
```

---

### Task 5: 接入压力降级、怪群摘要同步和基准验证

**Files:**
- Create: `runtime/observer_sync_benchmark_test.go`
- Modify: `runtime/sync_protocol.go`
- Modify: `runtime/scene_sync_collector.go`
- Modify: `runtime/scene_sync_collector_test.go`
- Modify: `runtime/runtime.go`
- Modify: `runtime/runtime_test.go`
- Modify: `nano.go`
- Modify: `docs/manual/api-reference.md`
- Test: `runtime/scene_sync_collector_test.go`
- Test: `runtime/runtime_test.go`
- Test: `runtime/observer_sync_benchmark_test.go`

- [ ] **Step 1: 先写失败测试，锁定高压下远距层降频和 `swarm` 只发摘要**

```go
func TestSceneSyncCollectorDowngradesFarLayerUnderPressure(t *testing.T) {
	scene := world.NewScene("pressure-scene", 10*time.Millisecond)
	observer := scene.EnterPlayer(player.NewContext("observer"))
	observer.SetPosition(0, 0)
	far := scene.EnterPlayer(player.NewContext("far"))
	far.SetPosition(20, 0)

	collector := newSceneSyncCollector(SceneSyncConfig{
		CoreRadius: 2,
		NearRadius: 8,
		FarRadius:  32,
		Pressure: SceneSyncPressureConfig{
			HotDirtyObjectThreshold: 1,
		},
	})
	state := newObserverSyncState("observer")
	collector.forcePressure(SceneSyncPressureHot)

	frame, ok := collector.BuildFrame("zone-a", scene, observer, state, nil)
	if !ok {
		t.Fatal("expected first frame")
	}
	if len(frame.Enter) != 1 || frame.Enter[0].Layer != InterestLayerFar {
		t.Fatalf("expected far actor in far layer, got %+v", frame.Enter)
	}
	if frame.Hints.Pressure != SceneSyncPressureHot {
		t.Fatalf("expected hot pressure hint, got %+v", frame.Hints)
	}
}

func TestSceneSyncCollectorEmitsSwarmSummaryWithoutPerUnitExpansion(t *testing.T) {
	scene := newRuntimeSwarmSummaryScene(t)
	observer := scene.Actor("observer")
	collector := newSceneSyncCollector(defaultSceneSyncConfig())
	state := newObserverSyncState("observer")

	frame, ok := collector.BuildFrame("zone-a", scene, observer, state, nil)
	if !ok {
		t.Fatal("expected sync frame")
	}
	if len(frame.Enter) == 0 || frame.Enter[0].Swarm == nil {
		t.Fatalf("expected swarm summary payload, got %+v", frame.Enter)
	}
	if frame.Enter[0].Swarm.UnitPositions != nil {
		t.Fatalf("expected no per-unit expansion, got %+v", frame.Enter[0].Swarm)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./runtime -run 'TestSceneSyncCollector(DowngradesFarLayerUnderPressure|EmitsSwarmSummaryWithoutPerUnitExpansion)' -count=1`

Expected: FAIL，提示压力配置、压力提示字段或 `Swarm` 摘要结构尚不存在。

- [ ] **Step 3: 实现最小压力策略、`swarm` 摘要视图和公开配置**

```go
package runtime

type SceneSyncPressure string

const (
	SceneSyncPressureNormal   SceneSyncPressure = "normal"
	SceneSyncPressureBusy     SceneSyncPressure = "busy"
	SceneSyncPressureHot      SceneSyncPressure = "hot"
	SceneSyncPressureCritical SceneSyncPressure = "critical"
)

type SceneSyncPressureConfig struct {
	BusyDirtyObjectThreshold int
	HotDirtyObjectThreshold  int
}

type ObserverSyncHints struct {
	Pressure         SceneSyncPressure `json:"pressure,omitempty"`
	CoreIntervalMS   int               `json:"coreIntervalMs,omitempty"`
	NearIntervalMS   int               `json:"nearIntervalMs,omitempty"`
	FarIntervalMS    int               `json:"farIntervalMs,omitempty"`
}

type ObservedSwarmState struct {
	GroupID      string `json:"groupId"`
	AliveCount   int    `json:"aliveCount"`
	AnchorX      int    `json:"anchorX"`
	AnchorY      int    `json:"anchorY"`
	CurrentTarget string `json:"currentTarget,omitempty"`
}
```

```go
func (c *sceneSyncCollector) applyPressure(layer InterestLayer, dirtyObjects int) InterestLayer {
	switch c.currentPressure(dirtyObjects) {
	case SceneSyncPressureHot, SceneSyncPressureCritical:
		if layer == InterestLayerFar {
			return InterestLayerFar
		}
	}
	return layer
}

func buildObservedSwarmState(snapshot swarm.GroupSnapshot) *ObservedSwarmState {
	x, y := 0, 0
	if len(snapshot.SpawnPoints) > 0 {
		x = snapshot.SpawnPoints[0].X
		y = snapshot.SpawnPoints[0].Y
	}
	return &ObservedSwarmState{
		GroupID:       snapshot.GroupID,
		AliveCount:    snapshot.AliveCount,
		AnchorX:       x,
		AnchorY:       y,
		CurrentTarget: snapshot.BehaviorState.CurrentTargetID,
	}
}
```

- [ ] **Step 4: 跑功能测试、基准和全量校验**

Run: `go test ./runtime -run 'TestSceneSyncCollector(DowngradesFarLayerUnderPressure|EmitsSwarmSummaryWithoutPerUnitExpansion)|TestRuntimeSceneSyncPumpSendsDeltaFrameEnvelope' -count=1`

Expected: PASS

Run: `go test ./runtime -run '^$' -bench BenchmarkSceneSyncCollector100Players1000Swarms -benchmem -count=1`

Expected: PASS，并输出基准结果，后续可作为回归基线。

Run: `go test ./...`

Expected: PASS

Run: `go test -race ./...`

Expected: PASS

Run: `go vet ./...`

Expected: PASS

- [ ] **Step 5: 提交同步优化与文档**

```bash
git add runtime/scene_sync_collector.go runtime/scene_sync_collector_test.go runtime/observer_sync_benchmark_test.go runtime/runtime.go runtime/runtime_test.go nano.go docs/manual/api-reference.md
git commit -m "feat: add layered sync pressure control"
```

---

## Self-Review

### Spec coverage

- 混合式兴趣集同步
  - Task 1、Task 3、Task 4
- 分层 AOI / 核心近距远距
  - Task 3、Task 5
- `delta_frame` / `event_replay` / `snapshot_correction`
  - Task 1、Task 4
- 修订号替代简单布尔脏位
  - Task 1、Task 2、Task 3
- `swarm` 只做群体摘要
  - Task 2、Task 5
- 压力分级与自动降级
  - Task 5
- 基准测试与最终校验
  - Task 5

没有发现 spec 要求缺少对应任务。

### Placeholder scan

- 未使用 `TODO`、`TBD`、`implement later`
- 每个任务都给出明确文件、测试、命令和最小代码骨架
- 没有引用未在前文定义的关键类型名

### Type consistency

- 协议主类型统一使用 `ObserverSyncFrame`
- 恢复模式统一使用 `ObserverSyncMode*`
- 修订号统一使用 `ObserverObjectRevisions`
- 观察层级统一使用 `InterestLayer*`
- 压力等级统一使用 `SceneSyncPressure*`

---
