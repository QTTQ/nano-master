# Grid Navigation And MoveTo Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 为当前框架补齐第一版后端权威格子寻路、`MoveTo` 路径跟随，以及 `webmmo` 的 LOL 风格输入。

**Architecture:** 本计划只实现设计说明中的前两阶段：`world/navigation` 提供纯后端格子寻路抽象与 A* 实现，`runtime` 负责保存玩家导航任务并在场景 Tick 中推进，`examples/demo/webmmo` 只发送左键选中、右键点地、`QWER/A` 输入意图。动态阻挡、怪物 AI 复用、NavMesh 保持为后续独立里程碑，避免本轮范围膨胀。

**Tech Stack:** Go、标准库、现有 `world/runtime` 场景 Tick、原生 HTML/CSS/JavaScript、SSE

---

## File Structure

### New files

- `world/navigation/types.go`
  - 定义 `Coord`、`Path`、`Options`、`Result`、`GridMap`、`Navigator` 等纯导航抽象
- `world/navigation/grid.go`
  - 实现第一版格子 A* 寻路
- `world/navigation/grid_test.go`
  - 覆盖最短路径、阻挡绕路、不可达、起终点异常
- `runtime/navigation_follow.go`
  - 保存 `MoveTo` 任务、注册场景导航驱动、逐 Tick 推进
- `runtime/navigation_follow_test.go`
  - 覆盖 `MovePlayerTo`、覆盖旧任务、单步移动中断、迁图清理、死亡清理

### Modified files

- `world/scene.go`
  - 挂载场景导航数据与导航 driver 的辅助入口
- `world/scene_test.go`
  - 覆盖场景导航挂载与导航 driver 不影响已有 Tick 流程
- `runtime/runtime.go`
  - 暴露 `MovePlayerTo`、在单步 `MovePlayer`/迁图/死亡等路径上清理导航任务
- `runtime/runtime_test.go`
  - 保持现有回归，并补框架级导航入口验证
- `examples/demo/webmmo/handlers.go`
  - 新增 `/api/action/move-to`
- `examples/demo/webmmo/demo.go`
  - 为 Demo 场景挂一份简单阻挡图
- `examples/demo/webmmo/demo_test.go`
  - 覆盖右键点地式 `move-to` 能推进到目标
- `examples/demo/webmmo/http_test.go`
  - 增加新的 HTTP helper 或复用现有 JSON helper
- `examples/demo/webmmo/static/index.html`
  - 更新提示文案，保留按钮同时补充 LOL 输入说明
- `examples/demo/webmmo/static/app.js`
  - 左键选中、右键点地、`QWER/A`
- `examples/demo/webmmo/README.md`
  - 记录新输入方式与调试按钮保留原因

### Out of scope for this plan

- 动态阻挡
- 怪物寻路追击
- 自由地形 / NavMesh
- Godot 导出工具本身

---

### Task 1: 建立纯后端格子寻路抽象与 A* 实现

**Files:**
- Create: `world/navigation/types.go`
- Create: `world/navigation/grid.go`
- Create: `world/navigation/grid_test.go`
- Test: `world/navigation/grid_test.go`

- [ ] **Step 1: 写失败测试，锁定格子寻路的最小能力**

```go
package navigation_test

import (
	"testing"

	"github.com/QTTQ/nano-masterai/world/navigation"
)

func TestGridNavigatorFindsPathAroundBlockedCells(t *testing.T) {
	grid := navigation.NewGridMap(5, 5, []navigation.Coord{
		{X: 1, Y: 0},
		{X: 1, Y: 1},
		{X: 1, Y: 2},
	})

	result := navigation.NewGridNavigator().FindPath(grid, navigation.Coord{X: 0, Y: 0}, navigation.Coord{X: 3, Y: 0}, navigation.Options{})
	if !result.Found {
		t.Fatalf("expected path to be found, got %+v", result)
	}
	if len(result.Path.Points) < 5 {
		t.Fatalf("expected detour path, got %+v", result.Path.Points)
	}
	if result.Path.Points[len(result.Path.Points)-1] != (navigation.Coord{X: 3, Y: 0}) {
		t.Fatalf("expected path to end at target, got %+v", result.Path.Points)
	}
}

func TestGridNavigatorReturnsNotFoundForUnreachableGoal(t *testing.T) {
	grid := navigation.NewGridMap(3, 3, []navigation.Coord{
		{X: 1, Y: 0},
		{X: 1, Y: 1},
		{X: 1, Y: 2},
	})

	result := navigation.NewGridNavigator().FindPath(grid, navigation.Coord{X: 0, Y: 1}, navigation.Coord{X: 2, Y: 1}, navigation.Options{})
	if result.Found {
		t.Fatalf("expected unreachable goal, got %+v", result)
	}
	if result.Reason == "" {
		t.Fatal("expected failure reason")
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./world/navigation -run 'TestGridNavigator(FindsPathAroundBlockedCells|ReturnsNotFoundForUnreachableGoal)' -count=1`

Expected: FAIL，提示 `world/navigation` 包或相关类型尚不存在。

- [ ] **Step 3: 写最小导航抽象与格子 A***

```go
package navigation

type Coord struct {
	X int
	Y int
}

type Path struct {
	Points []Coord
}

type Options struct {
	AllowDiagonal bool
}

type Result struct {
	Found  bool
	Path   Path
	Reason string
}

type Navigator interface {
	FindPath(grid GridMap, start, goal Coord, opts Options) Result
}
```

```go
package navigation

func NewGridNavigator() *GridNavigator {
	return &GridNavigator{}
}

type GridNavigator struct{}

func (n *GridNavigator) FindPath(grid GridMap, start, goal Coord, opts Options) Result {
	if !grid.InBounds(start) || !grid.InBounds(goal) {
		return Result{Reason: "start_or_goal_out_of_bounds"}
	}
	if grid.Blocked(start) || grid.Blocked(goal) {
		return Result{Reason: "start_or_goal_blocked"}
	}
	if start == goal {
		return Result{Found: true, Path: Path{Points: []Coord{start}}}
	}

	return findGridPath(grid, start, goal, opts)
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./world/navigation -run 'TestGridNavigator(FindsPathAroundBlockedCells|ReturnsNotFoundForUnreachableGoal)' -count=1`

Expected: PASS

- [ ] **Step 5: 提交当前变更**

```bash
git add world/navigation/types.go world/navigation/grid.go world/navigation/grid_test.go
git commit -m "feat: add grid navigation foundation"
```

---

### Task 2: 给场景挂载导航数据，并验证导航 driver 不破坏现有 Tick

**Files:**
- Modify: `world/scene.go`
- Modify: `world/scene_test.go`
- Test: `world/scene_test.go`

- [ ] **Step 1: 写失败测试，要求场景能挂载格子导航并保持 Tick 正常工作**

```go
func TestSceneCanAttachNavigationGridWithoutBreakingTicks(t *testing.T) {
	scene := world.NewScene("scene-nav", 10*time.Millisecond)
	scene.SetNavigationGrid(navigation.NewGridMap(4, 4, []navigation.Coord{
		{X: 2, Y: 2},
	}))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	time.Sleep(40 * time.Millisecond)
	if scene.TickCount() == 0 {
		t.Fatalf("expected scene ticks to continue after navigation grid attach")
	}
	grid := scene.NavigationGrid()
	if !grid.Blocked(navigation.Coord{X: 2, Y: 2}) {
		t.Fatalf("expected blocked cell to be preserved")
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./world -run TestSceneCanAttachNavigationGridWithoutBreakingTicks -count=1`

Expected: FAIL，提示 `SetNavigationGrid` 或 `NavigationGrid` 不存在。

- [ ] **Step 3: 为场景补最小导航挂载能力**

```go
type Scene struct {
	// ...
	navigationGrid *navigation.GridMap
}

func (s *Scene) SetNavigationGrid(grid navigation.GridMap) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cloned := grid.Clone()
	s.navigationGrid = &cloned
}

func (s *Scene) NavigationGrid() navigation.GridMap {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.navigationGrid == nil {
		return navigation.GridMap{}
	}
	return s.navigationGrid.Clone()
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./world -run TestSceneCanAttachNavigationGridWithoutBreakingTicks -count=1`

Expected: PASS

- [ ] **Step 5: 提交当前变更**

```bash
git add world/scene.go world/scene_test.go
git commit -m "feat: attach navigation grids to scenes"
```

---

### Task 3: 在运行时实现 `MovePlayerTo` 与路径跟随任务

**Files:**
- Create: `runtime/navigation_follow.go`
- Create: `runtime/navigation_follow_test.go`
- Modify: `runtime/runtime.go`
- Modify: `runtime/runtime_test.go`
- Test: `runtime/navigation_follow_test.go`

- [ ] **Step 1: 写失败测试，要求 `MovePlayerTo` 能把玩家推进到目标点**

```go
func TestRuntimeMovePlayerToFollowsGridPath(t *testing.T) {
	scene := world.NewScene("nav-runtime-scene", 10*time.Millisecond)
	scene.SetNavigationGrid(navigation.NewGridMap(6, 6, []navigation.Coord{
		{X: 1, Y: 0},
		{X: 1, Y: 1},
		{X: 1, Y: 2},
	}))
	zone := world.NewZone("nav-runtime-zone")
	zone.AddScene(scene)

	r := runtime.New()
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}
	if _, err := r.ConnectPlayer(connection.NewMemory("nav-hero"), "nav-hero", "nav-runtime-zone", "nav-runtime-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}

	if err := r.MovePlayerTo("nav-hero", 3, 0); err != nil {
		t.Fatalf("move player to target: %v", err)
	}
	time.Sleep(220 * time.Millisecond)

	actor := scene.Actor("nav-hero")
	if actor == nil {
		t.Fatal("expected player actor")
	}
	x, y := actor.Position()
	if x != 3 || y != 0 {
		t.Fatalf("expected player to reach target (3,0), got (%d,%d)", x, y)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./runtime -run TestRuntimeMovePlayerToFollowsGridPath -count=1`

Expected: FAIL，提示 `MovePlayerTo` 或导航跟随实现不存在。

- [ ] **Step 3: 实现最小导航任务管理与逐 Tick 推进**

```go
type moveTask struct {
	PlayerID string
	ZoneID   string
	SceneID  string
	Path     []navigation.Coord
	Index    int
}

func (r *Runtime) MovePlayerTo(playerID string, targetX, targetY int) error {
	playerCtx := r.gateway.Player(playerID)
	if playerCtx == nil {
		return errors.New("player not found")
	}
	zoneID, sceneID := playerCtx.Location()
	scene := r.world.Scene(zoneID, sceneID)
	if scene == nil {
		return errors.New("scene not found")
	}
	actor := scene.Actor(playerID)
	if actor == nil {
		return errors.New("player actor not found")
	}

	grid := scene.NavigationGrid()
	startX, startY := actor.Position()
	result := navigation.NewGridNavigator().FindPath(grid, navigation.Coord{X: startX, Y: startY}, navigation.Coord{X: targetX, Y: targetY}, navigation.Options{})
	if !result.Found {
		return errors.New(result.Reason)
	}
	r.setMoveTask(moveTask{
		PlayerID: playerID,
		ZoneID:   zoneID,
		SceneID:  sceneID,
		Path:     append([]navigation.Coord(nil), result.Path.Points...),
		Index:    1,
	})
	r.ensureNavigationDriver(zoneID, sceneID, scene)
	return nil
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./runtime -run TestRuntimeMovePlayerToFollowsGridPath -count=1`

Expected: PASS

- [ ] **Step 5: 提交当前变更**

```bash
git add runtime/navigation_follow.go runtime/navigation_follow_test.go runtime/runtime.go runtime/runtime_test.go
git commit -m "feat: add runtime move-to path following"
```

---

### Task 4: 锁定导航任务覆盖、中断与清理行为

**Files:**
- Modify: `runtime/navigation_follow_test.go`
- Modify: `runtime/runtime.go`
- Modify: `runtime/navigation_follow.go`
- Test: `runtime/navigation_follow_test.go`

- [ ] **Step 1: 写失败测试，要求新路径覆盖旧路径，单步移动中断导航**

```go
func TestRuntimeMovePlayerToCanBeOverriddenAndCancelledByManualMove(t *testing.T) {
	// 使用与前一个测试相同的场景装配
	if err := r.MovePlayerTo("nav-hero", 5, 0); err != nil {
		t.Fatalf("move to first target: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if err := r.MovePlayerTo("nav-hero", 0, 4); err != nil {
		t.Fatalf("override path: %v", err)
	}
	time.Sleep(120 * time.Millisecond)

	if err := r.MovePlayer("nav-hero", 1, 0); err != nil {
		t.Fatalf("manual move: %v", err)
	}
	time.Sleep(80 * time.Millisecond)

	task, ok := r.MoveTask("nav-hero")
	if ok || task.PlayerID != "" {
		t.Fatalf("expected manual move to cancel navigation task, got %+v ok=%v", task, ok)
	}
}
```

```go
func TestRuntimeTransferAndDeathClearMoveTask(t *testing.T) {
	if err := r.MovePlayerTo("nav-hero", 5, 0); err != nil {
		t.Fatalf("move to target: %v", err)
	}
	if _, err := r.TransferPlayer("nav-hero", "nav-runtime-zone", "other-scene"); err != nil {
		t.Fatalf("transfer player: %v", err)
	}
	if _, ok := r.MoveTask("nav-hero"); ok {
		t.Fatal("expected transfer to clear move task")
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./runtime -run 'TestRuntime(MovePlayerToCanBeOverriddenAndCancelledByManualMove|TransferAndDeathClearMoveTask)' -count=1`

Expected: FAIL，提示缺少任务查询或清理逻辑。

- [ ] **Step 3: 在运行时关键入口上统一清理导航任务**

```go
func (r *Runtime) MovePlayer(playerID string, dx, dy int) error {
	// ...
	r.clearMoveTask(playerID)
	r.interruptSkillCastOnMove(playerID)
	scene.EnqueueCommand(playerID, world.MoveCommand{DX: dx, DY: dy})
	return nil
}

func (r *Runtime) TransferPlayer(playerID, zoneID, sceneID string) (*world.SceneActor, error) {
	r.clearMoveTask(playerID)
	// 原有迁图逻辑继续执行
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./runtime -run 'TestRuntime(MovePlayerToFollowsGridPath|MovePlayerToCanBeOverriddenAndCancelledByManualMove|TransferAndDeathClearMoveTask)' -count=1`

Expected: PASS

- [ ] **Step 5: 提交当前变更**

```bash
git add runtime/navigation_follow.go runtime/navigation_follow_test.go runtime/runtime.go runtime/runtime_test.go
git commit -m "feat: handle move-to cancellation and cleanup"
```

---

### Task 5: 改造 `webmmo` 输入为 LOL 风格，并通过后端 `move-to` 走权威路径

**Files:**
- Modify: `examples/demo/webmmo/handlers.go`
- Modify: `examples/demo/webmmo/demo.go`
- Modify: `examples/demo/webmmo/demo_test.go`
- Modify: `examples/demo/webmmo/http_test.go`
- Modify: `examples/demo/webmmo/static/index.html`
- Modify: `examples/demo/webmmo/static/app.js`
- Modify: `examples/demo/webmmo/README.md`
- Test: `examples/demo/webmmo/demo_test.go`

- [ ] **Step 1: 写失败测试，要求 `move-to` HTTP 接口把角色推进到目标格**

```go
func TestDemoMoveToActionAdvancesPlayerToClickedTile(t *testing.T) {
	demo := newHTTPTestDemo(t)

	session := demo.mustConnect(t)
	demo.mustPostJSON(t, "/api/action/move-to", map[string]int{
		"x": 4,
		"y": 3,
	}, session)
	time.Sleep(220 * time.Millisecond)

	state := demo.mustState(t, session)
	self := findActor(state.Scene.Actors, session.PlayerID)
	if self == nil {
		t.Fatal("expected player actor")
	}
	if self.X != 4 || self.Y != 3 {
		t.Fatalf("expected player to reach (4,3), got (%d,%d)", self.X, self.Y)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./examples/demo/webmmo -run TestDemoMoveToActionAdvancesPlayerToClickedTile -count=1`

Expected: FAIL，提示 `/api/action/move-to` 还不存在或角色未推进到目标格。

- [ ] **Step 3: 实现 Demo 场景导航图、HTTP 入口与 LOL 风格输入**

```go
func (d *demoServer) handleMoveTo(w http.ResponseWriter, r *http.Request) {
	session, ok := d.requireSession(w, r)
	if !ok {
		return
	}
	var req struct {
		X int `json:"x"`
		Y int `json:"y"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := d.runtime.MovePlayerTo(session.PlayerID, req.X, req.Y); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
```

```js
canvas.addEventListener("contextmenu", async (event) => {
  event.preventDefault();
  const picked = pickActorAt(x, y);
  if (picked && picked.kind === "monster") {
    stateStore.selectedTargetId = picked.actorId;
    renderTargetCard();
    renderActorList();
    return;
  }
  const tile = pickTileAt(x, y);
  await postAction("/api/action/move-to", { x: tile.x, y: tile.y }, `已向 (${tile.x}, ${tile.y}) 发起移动。`, { refresh: false });
});

window.addEventListener("keydown", async (event) => {
  const key = event.key.toLowerCase();
  if (key === "a") {
    await triggerBasicAttack();
    return;
  }
  if (key === "q") {
    await triggerSkillSlot(1);
    return;
  }
});
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./examples/demo/webmmo -run TestDemoMoveToActionAdvancesPlayerToClickedTile -count=1`

Expected: PASS

- [ ] **Step 5: 提交当前变更**

```bash
git add examples/demo/webmmo/handlers.go examples/demo/webmmo/demo.go examples/demo/webmmo/demo_test.go examples/demo/webmmo/http_test.go examples/demo/webmmo/static/index.html examples/demo/webmmo/static/app.js examples/demo/webmmo/README.md
git commit -m "feat: add move-to and lol style demo input"
```

---

### Task 6: 全量回归与文档收口

**Files:**
- Modify: `examples/demo/webmmo/README.md`
- Modify: `docs/manual/api-reference.md`
- Test: `runtime/navigation_follow_test.go`
- Test: `examples/demo/webmmo/demo_test.go`

- [ ] **Step 1: 补 README 与 API 说明中的最终文案**

```md
- `POST /api/action/move-to`
  - 输入目标格坐标，由运行时执行权威路径跟随
- 输入方式
  - 左键：选中怪物
  - 右键：点击地面移动 / 点击怪物切目标
  - `QWER`：技能槽位
  - `A`：普攻
  - 方向按钮与方向键仍保留，用于调试和回归
```

- [ ] **Step 2: 运行导航与 Demo 定向测试**

Run: `go test ./world/navigation ./runtime ./examples/demo/webmmo -count=1`

Expected: PASS

- [ ] **Step 3: 运行全量回归**

Run: `go test ./...`

Expected: PASS

Run: `go test -race ./...`

Expected: PASS

Run: `go vet ./...`

Expected: PASS

- [ ] **Step 4: 提交最终收口**

```bash
git add examples/demo/webmmo/README.md docs/manual/api-reference.md
git commit -m "docs: document navigation and move-to input flow"
```

---

## Self-Review

### Spec coverage

- 第一阶段格子/瓦片寻路：Task 1、Task 2
- 第二阶段 `MoveTo / 自动跟随 / 右键点地`：Task 3、Task 4、Task 5
- Godot 兼容的后端权威边界：Task 1、Task 2、Task 3
- LOL 风格输入：Task 5、Task 6

### Intentional exclusions

- 动态阻挡、局部重算、怪物寻路复用：留到下一份计划
- 自由地形 / NavMesh：留到后续导航实现计划

### Type consistency check

- 统一使用 `navigation.Coord`
- 统一使用 `MovePlayerTo(playerID, x, y)`
- 运行时统一使用 `moveTask`

