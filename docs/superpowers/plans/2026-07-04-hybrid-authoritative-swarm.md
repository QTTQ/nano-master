# Hybrid Authoritative Swarm Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 为当前 MMO 后端框架补齐第一版“权威怪 + 轻量怪群”双模型能力，让同一场景可以同时承载 `SceneActor` 和轻量怪群，并通过统一场景快照对外同步。

**Architecture:** `world/swarm` 只负责轻量怪群的纯内存模型、批量扣血和稳定快照，不复用 `SceneActor`。`world.Scene` 负责把怪群注册到场景并把 `Actors` / `Swarms` 一起纳入统一快照。`runtime` 负责跨场景装配、实例模板蓝图恢复和对外 API 暴露，保证副本、重置、重连和状态同步仍走原有主路径。

**Tech Stack:** Go、标准库、现有 `world/runtime` Tick 与快照模型、现有实例蓝图与统一状态同步。

---

## File Structure

### New files

- `world/swarm/types.go`
  - 定义轻量怪群配置、目标模式、单位快照、怪群快照和批量伤害结果
- `world/swarm/group.go`
  - 实现轻量怪群的最小内存模型，包括创建、批量扣血、死亡结算、快照恢复
- `world/swarm/group_test.go`
  - 覆盖初始化、批量扣血、死亡统计、从快照恢复
- `runtime/swarm_runtime.go`
  - 提供运行时级怪群注册、批量伤害、查询入口
- `runtime/swarm_runtime_test.go`
  - 覆盖运行时接入、统一快照、实例模板怪群恢复

### Modified files

- `world/scene.go`
  - 挂载怪群注册表，并提供注册、删除、查询与快照聚合入口
- `world/sync.go`
  - 扩展 `SceneSnapshot`，新增 `Swarms` 字段
- `world/scene_test.go`
  - 覆盖场景注册轻量怪群、快照稳定排序、删群回收
- `runtime/runtime.go`
  - 暴露怪群 API，并在 `Runtime` 上保留最小公共入口
- `runtime/instance_scene_blueprint.go`
  - 把实例模板蓝图从“只记录非玩家 Actor”扩成“非玩家 Actor + 轻量怪群”
- `runtime/runtime_test.go`
  - 保持现有回归，并补框架级怪群入口与实例重置验证
- `nano.go`
  - 导出轻量怪群类型别名、常量和构造函数
- `docs/manual/api-reference.md`
  - 记录轻量怪群公开 API 与 `SceneSnapshot.Swarms` 契约

### Out of scope for this plan

- 轻量怪群逐只服务端寻路
- 轻量怪群完整仇恨表
- 轻量怪群逐只事件流与事件回放
- 轻量怪群掉落、邮件、奖励的业务规则编排
- `webmmo` 或 Godot 侧可视化展示

---

### Task 1: 建立 `world/swarm` 纯模型

**Files:**
- Create: `world/swarm/types.go`
- Create: `world/swarm/group.go`
- Create: `world/swarm/group_test.go`
- Test: `world/swarm/group_test.go`

- [ ] **Step 1: 先写失败测试，锁定怪群最小能力**

```go
package swarm_test

import (
	"reflect"
	"testing"

	"github.com/QTTQ/nano-masterai/world/navigation"
	"github.com/QTTQ/nano-masterai/world/swarm"
)

func TestGroupApplyDamageKillsUnitsAndKeepsRemainingCount(t *testing.T) {
	group, err := swarm.NewGroup(swarm.Config{
		GroupID:      "lane-pack",
		UnitCount:    3,
		UnitMaxHP:    10,
		AttackDamage: 4,
		TargetMode:   swarm.TargetModeNearestPlayer,
		SpawnPoints: []navigation.Coord{
			{X: 1, Y: 1},
			{X: 2, Y: 1},
			{X: 3, Y: 1},
		},
	})
	if err != nil {
		t.Fatalf("new group: %v", err)
	}

	result := group.ApplyDamage(25)
	if result.Killed != 2 {
		t.Fatalf("expected 2 killed units, got %+v", result)
	}
	if result.Remaining != 1 {
		t.Fatalf("expected 1 remaining unit, got %+v", result)
	}
	snapshot := group.Snapshot()
	if snapshot.AliveCount != 1 || snapshot.TotalCount != 3 {
		t.Fatalf("unexpected snapshot counts: %+v", snapshot)
	}
}

func TestRestoreGroupRebuildsSnapshotState(t *testing.T) {
	original, err := swarm.NewGroup(swarm.Config{
		GroupID:      "restore-pack",
		UnitCount:    2,
		UnitMaxHP:    12,
		AttackDamage: 3,
		TargetMode:   swarm.TargetModeNearestPlayer,
		SpawnPoints: []navigation.Coord{
			{X: 5, Y: 6},
			{X: 6, Y: 6},
		},
	})
	if err != nil {
		t.Fatalf("new group: %v", err)
	}
	original.ApplyDamage(13)

	restored, err := swarm.RestoreGroup(original.Snapshot())
	if err != nil {
		t.Fatalf("restore group: %v", err)
	}
	if !reflect.DeepEqual(restored.Snapshot(), original.Snapshot()) {
		t.Fatalf("expected restored snapshot to match original, restored=%+v original=%+v", restored.Snapshot(), original.Snapshot())
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./world/swarm -run 'Test(GroupApplyDamageKillsUnitsAndKeepsRemainingCount|RestoreGroupRebuildsSnapshotState)' -count=1`

Expected: FAIL，提示 `world/swarm` 包不存在，或 `NewGroup` / `RestoreGroup` 未定义。

- [ ] **Step 3: 写最小怪群模型实现**

```go
package swarm

import "github.com/QTTQ/nano-masterai/world/navigation"

type TargetMode string

const (
	TargetModeNearestPlayer TargetMode = "nearest_player"
)

type Config struct {
	GroupID      string
	UnitCount    int
	UnitMaxHP    int
	AttackDamage int
	TargetMode   TargetMode
	SpawnPoints  []navigation.Coord
}

type UnitSnapshot struct {
	Slot   int `json:"slot"`
	X      int `json:"x"`
	Y      int `json:"y"`
	Health int `json:"health"`
	MaxHP  int `json:"maxHP"`
	Alive  bool `json:"alive"`
}

type GroupSnapshot struct {
	GroupID      string         `json:"groupId"`
	TargetMode   TargetMode     `json:"targetMode"`
	AttackDamage int            `json:"attackDamage"`
	AliveCount   int            `json:"aliveCount"`
	TotalCount   int            `json:"totalCount"`
	Units        []UnitSnapshot `json:"units"`
}

type DamageResult struct {
	GroupID   string `json:"groupId"`
	Requested int    `json:"requested"`
	Applied   int    `json:"applied"`
	Killed    int    `json:"killed"`
	Remaining int    `json:"remaining"`
}
```

```go
package swarm

import "errors"

type Group struct {
	snapshot GroupSnapshot
}

func NewGroup(cfg Config) (*Group, error) {
	if cfg.GroupID == "" {
		return nil, errors.New("group id is required")
	}
	if cfg.UnitCount <= 0 || cfg.UnitMaxHP <= 0 {
		return nil, errors.New("unit count and max hp must be positive")
	}
	if len(cfg.SpawnPoints) == 0 {
		return nil, errors.New("spawn points are required")
	}

	units := make([]UnitSnapshot, 0, cfg.UnitCount)
	for i := 0; i < cfg.UnitCount; i++ {
		point := cfg.SpawnPoints[i%len(cfg.SpawnPoints)]
		units = append(units, UnitSnapshot{
			Slot:   i,
			X:      point.X,
			Y:      point.Y,
			Health: cfg.UnitMaxHP,
			MaxHP:  cfg.UnitMaxHP,
			Alive:  true,
		})
	}

	return &Group{
		snapshot: GroupSnapshot{
			GroupID:      cfg.GroupID,
			TargetMode:   cfg.TargetMode,
			AttackDamage: cfg.AttackDamage,
			AliveCount:   cfg.UnitCount,
			TotalCount:   cfg.UnitCount,
			Units:        units,
		},
	}, nil
}

func RestoreGroup(snapshot GroupSnapshot) (*Group, error) {
	if snapshot.GroupID == "" {
		return nil, errors.New("group id is required")
	}
	cloned := cloneSnapshot(snapshot)
	return &Group{snapshot: cloned}, nil
}

func (g *Group) ApplyDamage(amount int) DamageResult {
	result := DamageResult{GroupID: g.snapshot.GroupID, Requested: amount, Remaining: g.snapshot.AliveCount}
	for i := range g.snapshot.Units {
		if amount <= 0 {
			break
		}
		unit := &g.snapshot.Units[i]
		if !unit.Alive {
			continue
		}
		applied := min(amount, unit.Health)
		amount -= applied
		result.Applied += applied
		unit.Health -= applied
		if unit.Health == 0 {
			unit.Alive = false
			g.snapshot.AliveCount--
			result.Killed++
		}
	}
	result.Remaining = g.snapshot.AliveCount
	return result
}

func (g *Group) Snapshot() GroupSnapshot {
	return cloneSnapshot(g.snapshot)
}

func cloneSnapshot(src GroupSnapshot) GroupSnapshot {
	cloned := src
	if len(src.Units) > 0 {
		cloned.Units = make([]UnitSnapshot, len(src.Units))
		copy(cloned.Units, src.Units)
	}
	return cloned
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
```

- [ ] **Step 4: 回跑测试，确认模型成立**

Run: `go test ./world/swarm -run 'Test(GroupApplyDamageKillsUnitsAndKeepsRemainingCount|RestoreGroupRebuildsSnapshotState)' -count=1`

Expected: PASS

- [ ] **Step 5: 提交当前里程碑的纯模型部分**

```bash
git add world/swarm/types.go world/swarm/group.go world/swarm/group_test.go
git commit -m "feat: add lightweight swarm model"
```

---

### Task 2: 把轻量怪群挂入 `world.Scene` 并纳入统一快照

**Files:**
- Modify: `world/scene.go`
- Modify: `world/sync.go`
- Modify: `world/scene_test.go`
- Test: `world/scene_test.go`

- [ ] **Step 1: 先写失败测试，要求场景快照同时包含 `Actors` 与 `Swarms`**

```go
func TestSceneSnapshotIncludesRegisteredSwarms(t *testing.T) {
	scene := world.NewScene("scene-swarm", 10*time.Millisecond)
	scene.Enter(world.NewMonster("boss-1", 4, 4, 120))

	group, err := swarm.NewGroup(swarm.Config{
		GroupID:      "trash-pack",
		UnitCount:    2,
		UnitMaxHP:    8,
		AttackDamage: 2,
		TargetMode:   swarm.TargetModeNearestPlayer,
		SpawnPoints: []navigation.Coord{
			{X: 1, Y: 1},
			{X: 2, Y: 1},
		},
	})
	if err != nil {
		t.Fatalf("new swarm: %v", err)
	}
	if err := scene.RegisterSwarm(group); err != nil {
		t.Fatalf("register swarm: %v", err)
	}

	snapshot := scene.Snapshot()
	if len(snapshot.Actors) != 1 {
		t.Fatalf("expected 1 actor, got %+v", snapshot.Actors)
	}
	if len(snapshot.Swarms) != 1 {
		t.Fatalf("expected 1 swarm, got %+v", snapshot.Swarms)
	}
	if snapshot.Swarms[0].GroupID != "trash-pack" {
		t.Fatalf("unexpected swarm snapshot: %+v", snapshot.Swarms[0])
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./world -run TestSceneSnapshotIncludesRegisteredSwarms -count=1`

Expected: FAIL，提示 `RegisterSwarm` 不存在，或 `SceneSnapshot` 没有 `Swarms` 字段。

- [ ] **Step 3: 为场景补怪群注册表与稳定快照**

```go
type Scene struct {
	// ...
	swarms map[string]*swarm.Group
}

func NewScene(id string, interval time.Duration) *Scene {
	return &Scene{
		// ...
		swarms: map[string]*swarm.Group{},
	}
}

func (s *Scene) RegisterSwarm(group *swarm.Group) error {
	if group == nil {
		return errors.New("swarm group is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	snapshot := group.Snapshot()
	if _, exists := s.swarms[snapshot.GroupID]; exists {
		return errors.New("swarm group already exists")
	}
	restored, err := swarm.RestoreGroup(snapshot)
	if err != nil {
		return err
	}
	s.swarms[snapshot.GroupID] = restored
	return nil
}

func (s *Scene) RemoveSwarm(groupID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.swarms, groupID)
}

func (s *Scene) SwarmSnapshot(groupID string) (swarm.GroupSnapshot, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	group, ok := s.swarms[groupID]
	if !ok || group == nil {
		return swarm.GroupSnapshot{}, false
	}
	return group.Snapshot(), true
}

func (s *Scene) ApplySwarmDamage(groupID string, amount int) (swarm.DamageResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	group, ok := s.swarms[groupID]
	if !ok || group == nil {
		return swarm.DamageResult{}, errors.New("swarm group not found")
	}
	return group.ApplyDamage(amount), nil
}
```

```go
type SceneSnapshot struct {
	SceneID string               `json:"sceneId"`
	Version uint64               `json:"version"`
	Tick    int64                `json:"tick"`
	Actors  []ActorSnapshot      `json:"actors"`
	Swarms  []swarm.GroupSnapshot `json:"swarms,omitempty"`
}
```

```go
func (s *Scene) Snapshot() SceneSnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()

	actors := make([]ActorSnapshot, 0, len(s.actors))
	for _, actor := range s.actors {
		if actor == nil {
			continue
		}
		x, y := actor.Position()
		actors = append(actors, ActorSnapshot{
			ActorID: actor.ID(),
			Kind:    actor.Kind(),
			X:       x,
			Y:       y,
			Health:  actor.Health(),
			Barrier: actor.Barrier(),
			Shield:  actor.Shield(),
			MaxHP:   actor.MaxHealth(),
			Alive:   actor.Alive(),
		})
	}
	sort.Slice(actors, func(i, j int) bool {
		return actors[i].ActorID < actors[j].ActorID
	})

	swarms := make([]swarm.GroupSnapshot, 0, len(s.swarms))
	for _, group := range s.swarms {
		if group == nil {
			continue
		}
		swarms = append(swarms, group.Snapshot())
	}
	sort.Slice(swarms, func(i, j int) bool {
		return swarms[i].GroupID < swarms[j].GroupID
	})

	return SceneSnapshot{
		SceneID: s.id,
		Version: s.version.Load(),
		Tick:    s.ticks.Load(),
		Actors:  actors,
		Swarms:  swarms,
	}
}
```

- [ ] **Step 4: 回跑世界层测试**

Run: `go test ./world -run 'TestSceneSnapshotIncludesRegisteredSwarms|TestSceneSnapshotIncludesVersionAndActorState' -count=1`

Expected: PASS

- [ ] **Step 5: 提交场景集成**

```bash
git add world/scene.go world/sync.go world/scene_test.go
git commit -m "feat: add swarm snapshots to scenes"
```

---

### Task 3: 让 `runtime` 与实例蓝图正式支持轻量怪群

**Files:**
- Create: `runtime/swarm_runtime.go`
- Create: `runtime/swarm_runtime_test.go`
- Modify: `runtime/runtime.go`
- Modify: `runtime/instance_scene_blueprint.go`
- Modify: `runtime/runtime_test.go`
- Modify: `nano.go`
- Test: `runtime/swarm_runtime_test.go`

- [ ] **Step 1: 先写失败测试，锁定运行时与实例模板能力**

```go
func TestRuntimeDamageSceneSwarmUpdatesAuthoritativeSnapshot(t *testing.T) {
	r := runtime.New()
	scene := world.NewScene("swarm-runtime-scene", 10*time.Millisecond)
	zone := world.NewZone("swarm-runtime-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	group, err := swarm.NewGroup(swarm.Config{
		GroupID:      "runtime-pack",
		UnitCount:    3,
		UnitMaxHP:    10,
		AttackDamage: 5,
		TargetMode:   swarm.TargetModeNearestPlayer,
		SpawnPoints: []navigation.Coord{
			{X: 1, Y: 1},
			{X: 2, Y: 1},
			{X: 3, Y: 1},
		},
	})
	if err != nil {
		t.Fatalf("new group: %v", err)
	}
	if err := r.RegisterSceneSwarm("swarm-runtime-zone", "swarm-runtime-scene", group); err != nil {
		t.Fatalf("register scene swarm: %v", err)
	}

	result, err := r.DamageSceneSwarm("swarm-runtime-zone", "swarm-runtime-scene", "runtime-pack", 21)
	if err != nil {
		t.Fatalf("damage swarm: %v", err)
	}
	if result.Killed != 2 || result.Remaining != 1 {
		t.Fatalf("unexpected damage result: %+v", result)
	}

	snapshot, err := r.SceneSnapshot("swarm-runtime-zone", "swarm-runtime-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if len(snapshot.Swarms) != 1 || snapshot.Swarms[0].AliveCount != 1 {
		t.Fatalf("unexpected snapshot swarms: %+v", snapshot.Swarms)
	}
}

func TestInstanceSceneBlueprintRestoresTemplateSwarms(t *testing.T) {
	r := runtime.New()
	lobby := world.NewScene("swarm-lobby", 10*time.Millisecond)
	template := world.NewScene("swarm-template", 10*time.Millisecond)
	zone := world.NewZone("swarm-instance-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}
	if _, err := r.ConnectPlayer(connection.NewMemory("swarm-player-a"), "swarm-player-a", "swarm-instance-zone", "swarm-lobby"); err != nil {
		t.Fatalf("connect player: %v", err)
	}

	group, err := swarm.NewGroup(swarm.Config{
		GroupID:      "instance-pack",
		UnitCount:    2,
		UnitMaxHP:    9,
		AttackDamage: 2,
		TargetMode:   swarm.TargetModeNearestPlayer,
		SpawnPoints: []navigation.Coord{
			{X: 8, Y: 8},
			{X: 9, Y: 8},
		},
	})
	if err != nil {
		t.Fatalf("new group: %v", err)
	}
	if err := template.RegisterSwarm(group); err != nil {
		t.Fatalf("register template swarm: %v", err)
	}

	instance, err := r.CreateInstance("swarm-instance-zone", "swarm-template", []string{"swarm-player-a"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}

	scene := r.World().Scene(instance.ZoneID, instance.SceneID)
	snapshot := scene.Snapshot()
	if len(snapshot.Swarms) != 1 || snapshot.Swarms[0].GroupID != "instance-pack" {
		t.Fatalf("expected template swarm to be copied into instance, got %+v", snapshot.Swarms)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./runtime -run 'Test(RuntimeDamageSceneSwarmUpdatesAuthoritativeSnapshot|InstanceSceneBlueprintRestoresTemplateSwarms)' -count=1`

Expected: FAIL，提示 `RegisterSceneSwarm` / `DamageSceneSwarm` 不存在，或实例蓝图未恢复 `Swarms`。

- [ ] **Step 3: 实现运行时 API 与实例蓝图恢复**

```go
package runtime

import (
	"errors"

	"github.com/QTTQ/nano-masterai/world/swarm"
)

func (r *Runtime) RegisterSceneSwarm(zoneID, sceneID string, group *swarm.Group) error {
	scene := r.world.Scene(zoneID, sceneID)
	if scene == nil {
		return errors.New("scene not found")
	}
	return scene.RegisterSwarm(group)
}

func (r *Runtime) DamageSceneSwarm(zoneID, sceneID, groupID string, amount int) (swarm.DamageResult, error) {
	scene := r.world.Scene(zoneID, sceneID)
	if scene == nil {
		return swarm.DamageResult{}, errors.New("scene not found")
	}
	return scene.ApplySwarmDamage(groupID, amount)
}

func (r *Runtime) SceneSwarmSnapshot(zoneID, sceneID, groupID string) (swarm.GroupSnapshot, error) {
	scene := r.world.Scene(zoneID, sceneID)
	if scene == nil {
		return swarm.GroupSnapshot{}, errors.New("scene not found")
	}
	snapshot, ok := scene.SwarmSnapshot(groupID)
	if !ok {
		return swarm.GroupSnapshot{}, errors.New("swarm group not found")
	}
	return snapshot, nil
}
```

```go
type instanceSceneBlueprint struct {
	NonPlayers []world.ActorSnapshot
	Swarms     []swarm.GroupSnapshot
}

func buildInstanceSceneBlueprint(template *world.Scene) instanceSceneBlueprint {
	if template == nil {
		return instanceSceneBlueprint{}
	}
	snapshot := template.Snapshot()
	blueprint := instanceSceneBlueprint{
		NonPlayers: make([]world.ActorSnapshot, 0, len(snapshot.Actors)),
		Swarms:     cloneSwarmSnapshots(snapshot.Swarms),
	}
	for _, actor := range snapshot.Actors {
		if actor.Kind == world.ActorKindPlayer {
			continue
		}
		blueprint.NonPlayers = append(blueprint.NonPlayers, actor)
	}
	return blueprint
}

func applyInstanceSceneBlueprint(scene *world.Scene, blueprint instanceSceneBlueprint) {
	if scene == nil {
		return
	}
	current := scene.Snapshot()
	for _, actor := range current.Actors {
		if actor.Kind == world.ActorKindPlayer {
			continue
		}
		scene.LeaveActor(actor.ActorID)
	}
	for _, current := range scene.Snapshot().Swarms {
		scene.RemoveSwarm(current.GroupID)
	}
	for _, actor := range blueprint.NonPlayers {
		switch actor.Kind {
		case world.ActorKindMonster:
			scene.Enter(world.NewMonster(actor.ActorID, actor.X, actor.Y, actor.MaxHP))
		}
	}
	for _, swarmSnapshot := range blueprint.Swarms {
		group, err := swarm.RestoreGroup(swarmSnapshot)
		if err != nil {
			continue
		}
		_ = scene.RegisterSwarm(group)
	}
}

func cloneSwarmSnapshots(src []swarm.GroupSnapshot) []swarm.GroupSnapshot {
	if len(src) == 0 {
		return nil
	}
	cloned := make([]swarm.GroupSnapshot, len(src))
	for i, snapshot := range src {
		cloned[i] = snapshot
		if len(snapshot.Units) > 0 {
			cloned[i].Units = make([]swarm.UnitSnapshot, len(snapshot.Units))
			copy(cloned[i].Units, snapshot.Units)
		}
	}
	return cloned
}
```

```go
type (
	SwarmTargetMode    = swarm.TargetMode
	SwarmConfig        = swarm.Config
	SwarmGroup         = swarm.Group
	SwarmGroupSnapshot = swarm.GroupSnapshot
	SwarmUnitSnapshot  = swarm.UnitSnapshot
	SwarmDamageResult  = swarm.DamageResult
)

const (
	SwarmTargetModeNearestPlayer = swarm.TargetModeNearestPlayer
)

func NewSwarmGroup(cfg SwarmConfig) (*SwarmGroup, error) {
	return swarm.NewGroup(cfg)
}
```

- [ ] **Step 4: 回跑运行时怪群测试与关键回归**

Run: `go test ./runtime -run 'Test(RuntimeDamageSceneSwarmUpdatesAuthoritativeSnapshot|InstanceSceneBlueprintRestoresTemplateSwarms|TestRuntimeSceneEventsUseUnifiedStateSyncEnvelope)' -count=1`

Expected: PASS

- [ ] **Step 5: 提交运行时集成**

```bash
git add runtime/swarm_runtime.go runtime/swarm_runtime_test.go runtime/runtime.go runtime/instance_scene_blueprint.go runtime/runtime_test.go nano.go
git commit -m "feat: integrate lightweight swarms into runtime"
```

---

### Task 4: 补齐文档并做全量校验

**Files:**
- Modify: `docs/manual/api-reference.md`
- Test: `world/swarm/group_test.go`
- Test: `world/scene_test.go`
- Test: `runtime/swarm_runtime_test.go`

- [ ] **Step 1: 更新公开文档，明确怪群 API 与快照契约**

```md
- 轻量怪群：
  - `nano.NewSwarmGroup(cfg)`
  - `runtime.RegisterSceneSwarm`
  - `runtime.DamageSceneSwarm`
  - `runtime.SceneSwarmSnapshot`
- 场景快照：
  - `SceneSnapshot.Actors`
  - `SceneSnapshot.Swarms`
```

- [ ] **Step 2: 运行针对性测试**

Run: `go test ./world/swarm ./world ./runtime -run 'Test(Group|SceneSnapshotIncludesRegisteredSwarms|RuntimeDamageSceneSwarmUpdatesAuthoritativeSnapshot|InstanceSceneBlueprintRestoresTemplateSwarms)' -count=1`

Expected: PASS

- [ ] **Step 3: 运行全量单测**

Run: `go test ./...`

Expected: PASS

- [ ] **Step 4: 运行并发与静态检查**

Run: `go test -race ./...`

Expected: PASS

Run: `go vet ./...`

Expected: PASS

- [ ] **Step 5: 提交文档与最终收口**

```bash
git add docs/manual/api-reference.md
git commit -m "docs: document lightweight swarm runtime support"
```

---

## Self-Review

- 设计说明里的“新包位置、核心类型、运行时装配接口、广播快照最小形态”都已映射到 Task 1-3。
- 设计说明里的“创建怪群、场景注册、批量扣血、批量死亡、查询剩余数量”都落在 `world/swarm` 与 `runtime/swarm_runtime.go`。
- 设计说明里要求“广播必须区分 `SceneActor` 和 `Swarm`”已通过 `SceneSnapshot.Actors` + `SceneSnapshot.Swarms` 落地。
- 第一阶段明确不做的寻路、仇恨、逐只事件流、Godot 专属协议，已列入 out of scope，避免本轮范围膨胀。
