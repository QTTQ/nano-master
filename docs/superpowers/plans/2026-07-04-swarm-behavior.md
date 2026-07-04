# Swarm Behavior Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 为轻量怪群补齐第一版自动选目标与自动攻击行为，让场景 Tick 能驱动 swarm 对附近玩家造成权威伤害。

**Architecture:** 在 `world/swarm` 中补行为配置与状态机，但不让它直接依赖 `Scene`。`world` 层新增专用 swarm 战斗驱动，在每个 Tick 中查找最近玩家、推进目标状态、触发攻击，并继续复用现有 `Scene` 权威伤害入口。`runtime` 只暴露安装驱动和查询的薄入口，保持现有主路径一致。

**Tech Stack:** Go、标准库、现有 `world.Scene` Tick/快照/战斗结算模型、现有 `runtime` 场景装配。

---

## File Structure

### New files

- `world/swarm/behavior.go`
  - 定义怪群行为配置、目标状态推进和攻击冷却逻辑
- `world/swarm/behavior_test.go`
  - 覆盖目标选择、脱战和攻击冷却纯模型规则
- `world/swarm_combat_driver.go`
  - 场景 Tick 驱动，负责把 swarm 行为规则接进 `world.Scene`
- `world/swarm_combat_driver_test.go`
  - 覆盖场景内自动选最近玩家、自动攻击、脱战
- `runtime/swarm_driver_runtime.go`
  - 运行时安装 swarm driver 的公共入口
- `runtime/swarm_driver_runtime_test.go`
  - 覆盖 runtime 安装驱动后 swarm 自动攻击玩家

### Modified files

- `world/swarm/types.go`
  - 给配置、快照增加行为字段和运行态字段
- `world/swarm/group.go`
  - 维护目标状态、攻击冷却和快照恢复
- `world/swarm/group_test.go`
  - 保持已有怪群纯模型回归，并补行为状态快照回归
- `world/scene.go`
  - 增加场景查询辅助与 swarm 攻击需要的最小桥接方法
- `world/sync.go`
  - 扩展 `SceneSnapshot.Swarms` 里可见的行为状态字段
- `runtime/runtime.go`
  - 暴露最小 swarm driver 安装入口
- `nano.go`
  - 导出 swarm 行为配置与安装入口
- `docs/manual/api-reference.md`
  - 补充 swarm 行为层公开 API

### Out of scope for this plan

- 逐只服务端寻路
- 波次刷怪编排
- Godot 专属协议
- 奖励、掉落、邮件联动

### Task 1: 扩展 `world/swarm` 纯模型行为状态

**Files:**
- Create: `world/swarm/behavior.go`
- Create: `world/swarm/behavior_test.go`
- Modify: `world/swarm/types.go`
- Modify: `world/swarm/group.go`
- Modify: `world/swarm/group_test.go`
- Test: `world/swarm/behavior_test.go`

- [ ] **Step 1: 先写失败测试，锁定目标选择、脱战和攻击冷却**

```go
package swarm

import "testing"

func TestGroupAcquireNearestTargetAndBecomeReadyAtTick(t *testing.T) {
	group, err := NewGroup(Config{
		GroupID:      "behavior_nearest",
		UnitCount:    3,
		UnitMaxHP:    10,
		AttackDamage: 4,
		TargetMode:   TargetModeNearestPlayer,
		SpawnPoints:  []Point{{X: 5, Y: 5}},
		Behavior: BehaviorConfig{
			AcquireRadius:       6,
			AttackRadius:        1,
			AttackIntervalTicks: 3,
		},
	})
	if err != nil {
		t.Fatalf("new group: %v", err)
	}

	state := group.UpdateBehavior(BehaviorInput{
		SceneTick: 10,
		Candidates: []TargetCandidate{
			{ActorID: "far", Distance: 4, Alive: true},
			{ActorID: "near", Distance: 1, Alive: true},
		},
	})
	if state.CurrentTargetID != "near" {
		t.Fatalf("expected nearest target near, got %+v", state)
	}
	if !state.InCombat {
		t.Fatalf("expected group to enter combat")
	}
	if state.AttackReady {
		t.Fatalf("expected attack not ready on first acquire when cooldown not elapsed")
	}

	state = group.UpdateBehavior(BehaviorInput{
		SceneTick: 13,
		Candidates: []TargetCandidate{
			{ActorID: "near", Distance: 1, Alive: true},
		},
	})
	if !state.AttackReady {
		t.Fatalf("expected attack ready at tick 13, got %+v", state)
	}
}

func TestGroupLosesTargetWhenNoAliveCandidateRemains(t *testing.T) {
	group, err := NewGroup(Config{
		GroupID:      "behavior_reset",
		UnitCount:    2,
		UnitMaxHP:    10,
		AttackDamage: 3,
		TargetMode:   TargetModeNearestPlayer,
		SpawnPoints:  []Point{{X: 1, Y: 1}},
		Behavior: BehaviorConfig{
			AcquireRadius:       5,
			AttackRadius:        1,
			AttackIntervalTicks: 2,
		},
	})
	if err != nil {
		t.Fatalf("new group: %v", err)
	}

	group.UpdateBehavior(BehaviorInput{
		SceneTick: 1,
		Candidates: []TargetCandidate{
			{ActorID: "hero", Distance: 1, Alive: true},
		},
	})
	state := group.UpdateBehavior(BehaviorInput{
		SceneTick:   2,
		Candidates:  nil,
		TargetAlive: false,
	})
	if state.CurrentTargetID != "" {
		t.Fatalf("expected cleared target, got %+v", state)
	}
	if state.InCombat {
		t.Fatalf("expected out of combat, got %+v", state)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./world/swarm -run 'TestGroupAcquireNearestTargetAndBecomeReadyAtTick|TestGroupLosesTargetWhenNoAliveCandidateRemains' -count=1`

Expected: FAIL，提示 `BehaviorConfig`、`BehaviorInput`、`TargetCandidate` 或 `UpdateBehavior` 未定义。

- [ ] **Step 3: 写最小行为状态模型实现**

```go
package swarm

type BehaviorConfig struct {
	AcquireRadius       int
	AttackRadius        int
	AttackIntervalTicks int64
}

type TargetCandidate struct {
	ActorID   string
	Distance  int
	Alive     bool
}

type BehaviorInput struct {
	SceneTick  int64
	Candidates []TargetCandidate
	TargetAlive bool
}

type BehaviorState struct {
	CurrentTargetID string
	InCombat        bool
	NextAttackTick  int64
	AttackReady     bool
}
```

```go
func (g *Group) UpdateBehavior(input BehaviorInput) BehaviorState {
	if g == nil {
		return BehaviorState{}
	}
	next := pickNearestCandidate(input.Candidates, g.behavior.acquireRadius)
	if next.ActorID == "" {
		g.currentTargetID = ""
		g.inCombat = false
		return g.behaviorState(input.SceneTick)
	}
	if g.currentTargetID != next.ActorID {
		g.currentTargetID = next.ActorID
		g.nextAttackTick = input.SceneTick + g.behavior.attackIntervalTicks
	}
	g.inCombat = true
	return g.behaviorState(input.SceneTick)
}
```

- [ ] **Step 4: 回跑纯模型测试**

Run: `go test ./world/swarm -run 'TestGroupAcquireNearestTargetAndBecomeReadyAtTick|TestGroupLosesTargetWhenNoAliveCandidateRemains|TestGroupApplyDamageKillsUnitsAndKeepsRemainingCount|TestRestoreGroupRebuildsSnapshotState' -count=1`

Expected: PASS

- [ ] **Step 5: 提交纯模型行为层**

```bash
git add world/swarm/types.go world/swarm/group.go world/swarm/group_test.go world/swarm/behavior.go world/swarm/behavior_test.go
git commit -m "feat: add swarm behavior state model"
```

### Task 2: 在 `world` 层接入 swarm 战斗驱动

**Files:**
- Create: `world/swarm_combat_driver.go`
- Create: `world/swarm_combat_driver_test.go`
- Modify: `world/scene.go`
- Modify: `world/sync.go`
- Modify: `world/scene_test.go`
- Test: `world/swarm_combat_driver_test.go`

- [ ] **Step 1: 先写失败测试，锁定自动选最近玩家和自动攻击**

```go
func TestSwarmCombatDriverAttacksNearestPlayer(t *testing.T) {
	scene := world.NewScene("swarm-combat-driver", 5*time.Millisecond)
	heroNear := player.New("hero-near")
	heroFar := player.New("hero-far")
	nearActor := scene.EnterPlayer(heroNear)
	farActor := scene.EnterPlayer(heroFar)
	nearActor.SetPosition(5, 6)
	nearActor.SetSpawnPosition(5, 6)
	farActor.SetPosition(5, 9)
	farActor.SetSpawnPosition(5, 9)

	group, err := swarm.NewGroup(swarm.Config{
		GroupID:      "swarm-driver-pack",
		UnitCount:    4,
		UnitMaxHP:    10,
		AttackDamage: 6,
		TargetMode:   swarm.TargetModeNearestPlayer,
		SpawnPoints:  []swarm.Point{{X: 5, Y: 5}},
		Behavior: swarm.BehaviorConfig{
			AcquireRadius:       5,
			AttackRadius:        1,
			AttackIntervalTicks: 1,
		},
	})
	if err != nil {
		t.Fatalf("new group: %v", err)
	}
	if err := scene.RegisterSwarm(group); err != nil {
		t.Fatalf("register swarm: %v", err)
	}

	scene.AddDriver(world.NewSwarmCombatDriver())

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	deadline := time.Now().Add(300 * time.Millisecond)
	for time.Now().Before(deadline) && nearActor.Health() == nearActor.MaxHealth() {
		time.Sleep(10 * time.Millisecond)
	}
	if nearActor.Health() >= nearActor.MaxHealth() {
		t.Fatalf("expected nearby player to take damage")
	}
	if farActor.Health() != farActor.MaxHealth() {
		t.Fatalf("expected far player to remain untouched, got %d", farActor.Health())
	}

	snapshot := scene.Snapshot()
	if len(snapshot.Swarms) != 1 || snapshot.Swarms[0].CurrentTargetID != "hero-near" {
		t.Fatalf("expected swarm target hero-near, got %+v", snapshot.Swarms)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./world -run TestSwarmCombatDriverAttacksNearestPlayer -count=1`

Expected: FAIL，提示 `NewSwarmCombatDriver` 未定义，或 `SceneSnapshot.Swarms` 缺少目标/战斗状态字段。

- [ ] **Step 3: 实现场景驱动和最小查询桥接**

```go
type SwarmCombatDriver struct{}

func NewSwarmCombatDriver() *SwarmCombatDriver {
	return &SwarmCombatDriver{}
}

func (d *SwarmCombatDriver) Tick(scene *Scene) {
	if d == nil || scene == nil {
		return
	}
	snapshot := scene.Snapshot()
	for _, group := range snapshot.Swarms {
		candidates := scene.swarmTargetCandidates(group)
		state, attacked := scene.TickSwarmBehavior(group.GroupID, candidates, snapshot.Tick)
		if attacked && state.CurrentTargetID != "" {
			scene.ApplyEffectDamage("", state.CurrentTargetID, "swarm_attack", group.AttackDamage)
		}
	}
}
```

- [ ] **Step 4: 回跑 world 层相关测试**

Run: `go test ./world -run 'TestSwarmCombatDriverAttacksNearestPlayer|TestSceneSnapshotIncludesRegisteredSwarms|TestSceneApplySwarmDamageUpdatesStateAndCounts' -count=1`

Expected: PASS

- [ ] **Step 5: 提交场景驱动层**

```bash
git add world/scene.go world/sync.go world/scene_test.go world/swarm_combat_driver.go world/swarm_combat_driver_test.go
git commit -m "feat: add swarm combat driver"
```

### Task 3: 通过 `runtime` 暴露 swarm driver 安装入口

**Files:**
- Create: `runtime/swarm_driver_runtime.go`
- Create: `runtime/swarm_driver_runtime_test.go`
- Modify: `runtime/runtime.go`
- Modify: `nano.go`
- Modify: `docs/manual/api-reference.md`
- Test: `runtime/swarm_driver_runtime_test.go`

- [ ] **Step 1: 先写失败测试，锁定 runtime 装配入口**

```go
func TestRuntimeInstallSceneSwarmCombatDriverMakesSwarmAttackPlayers(t *testing.T) {
	r := runtime.New()
	scene := world.NewScene("runtime-swarm-driver-scene", 5*time.Millisecond)
	zone := world.NewZone("runtime-swarm-driver-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	group, err := swarm.NewGroup(swarm.Config{
		GroupID:      "runtime-driver-pack",
		UnitCount:    3,
		UnitMaxHP:    10,
		AttackDamage: 5,
		TargetMode:   swarm.TargetModeNearestPlayer,
		SpawnPoints:  []swarm.Point{{X: 2, Y: 2}},
		Behavior: swarm.BehaviorConfig{
			AcquireRadius:       4,
			AttackRadius:        1,
			AttackIntervalTicks: 1,
		},
	})
	if err != nil {
		t.Fatalf("new group: %v", err)
	}
	if err := r.RegisterSceneSwarm("runtime-swarm-driver-zone", "runtime-swarm-driver-scene", group); err != nil {
		t.Fatalf("register swarm: %v", err)
	}
	if err := r.InstallSceneSwarmCombatDriver("runtime-swarm-driver-zone", "runtime-swarm-driver-scene"); err != nil {
		t.Fatalf("install swarm combat driver: %v", err)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./runtime -run TestRuntimeInstallSceneSwarmCombatDriverMakesSwarmAttackPlayers -count=1`

Expected: FAIL，提示 `InstallSceneSwarmCombatDriver` 未定义。

- [ ] **Step 3: 写最小 runtime 装配入口并补公开 API**

```go
func (r *Runtime) InstallSceneSwarmCombatDriver(zoneID, sceneID string) error {
	scene := r.world.Scene(zoneID, sceneID)
	if scene == nil {
		return errors.New("scene not found")
	}
	scene.AddDriver(world.NewSwarmCombatDriver())
	return nil
}
```

```go
// nano.go
func InstallSceneSwarmCombatDriver(r *Runtime, zoneID, sceneID string) error {
	return r.InstallSceneSwarmCombatDriver(zoneID, sceneID)
}
```

- [ ] **Step 4: 回跑 runtime 层相关测试**

Run: `go test ./runtime -run 'TestRuntimeInstallSceneSwarmCombatDriverMakesSwarmAttackPlayers|TestRuntimeDamageSceneSwarmUpdatesAuthoritativeSnapshot' -count=1`

Expected: PASS

- [ ] **Step 5: 完整回归并提交**

Run: `go test ./...`

Expected: PASS

```bash
git add runtime/swarm_driver_runtime.go runtime/swarm_driver_runtime_test.go runtime/runtime.go nano.go docs/manual/api-reference.md
git commit -m "feat: expose swarm combat driver runtime api"
```
