# Web MMO Demo Mini-Game Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 把 `examples/demo/webmmo` 收口成一个真正可玩的单人副本小游戏，完整展示场景战斗、实例流程、奖励结算、重置和回城能力。

**Architecture:** 继续沿用 Go 单进程 Demo 结构，不引入新构建链路。后端在现有统一状态模型上补“副本流程摘要”和最小玩法编排，前端把副本信息渲染成小游戏 HUD，并通过现有 SSE 主通道承接高频战斗更新。

**Tech Stack:** Go、标准库 `net/http`、SSE、原生 `HTML/CSS/JavaScript`

---

### Task 1: 扩展统一状态模型，暴露副本小游戏摘要

**Files:**
- Modify: `examples/demo/webmmo/demo_test.go`
- Modify: `examples/demo/webmmo/demo.go`
- Modify: `examples/demo/webmmo/state.go`
- Test: `examples/demo/webmmo/demo_test.go`

- [ ] **Step 1: 写失败测试，要求进本后状态里带副本摘要**

```go
func TestDemoStateIncludesInstanceProgressAfterEnteringInstance(t *testing.T) {
	demo := newHTTPTestDemo(t)

	session := demo.mustConnect(t)
	demo.mustPostJSON(t, "/api/action/instance", map[string]string{}, session)

	state := demo.mustState(t, session)
	if state.Instance == nil {
		t.Fatal("expected instance summary after entering instance")
	}
	if state.Instance.InstanceID == "" {
		t.Fatal("expected instance id")
	}
	if state.Instance.Status != "active" {
		t.Fatalf("expected active instance status, got %s", state.Instance.Status)
	}
	if state.Instance.Objective == "" {
		t.Fatal("expected instance objective")
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./examples/demo/webmmo -run TestDemoStateIncludesInstanceProgressAfterEnteringInstance -count=1`

Expected: FAIL，提示 `demoState` 中缺少 `Instance` 字段或值为空。

- [ ] **Step 3: 用最小代码补副本摘要构建**

```go
type demoInstanceView struct {
	InstanceID      string `json:"instanceId"`
	SceneTemplateID string `json:"sceneTemplateId"`
	SceneID         string `json:"sceneId"`
	Status          string `json:"status"`
	CurrentWave     int    `json:"currentWave"`
	TotalWaves      int    `json:"totalWaves"`
	BossID          string `json:"bossId,omitempty"`
	Objective       string `json:"objective"`
	CanReset        bool   `json:"canReset"`
	CanLeave        bool   `json:"canLeave"`
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./examples/demo/webmmo -run TestDemoStateIncludesInstanceProgressAfterEnteringInstance -count=1`

Expected: PASS

- [ ] **Step 5: 提交当前变更**

```bash
git add examples/demo/webmmo/demo_test.go examples/demo/webmmo/demo.go examples/demo/webmmo/state.go
git commit -m "feat: expose demo instance summary"
```

### Task 2: 用失败测试锁定副本波次推进与 Boss 结算

**Files:**
- Modify: `examples/demo/webmmo/demo_test.go`
- Modify: `examples/demo/webmmo/demo.go`
- Modify: `examples/demo/webmmo/handlers.go`
- Test: `examples/demo/webmmo/demo_test.go`

- [ ] **Step 1: 写失败测试，要求清怪后推进到 Boss 波并可胜利结算**

```go
func TestDemoInstanceAdvancesToBossAndCompletesVictory(t *testing.T) {
	demo := newHTTPTestDemo(t)

	session := demo.mustConnect(t)
	demo.mustPostJSON(t, "/api/action/instance", map[string]string{}, session)

	if err := demo.clearCurrentSceneMonsters(session.PlayerID); err != nil {
		t.Fatalf("clear first wave monsters: %v", err)
	}
	time.Sleep(120 * time.Millisecond)

	mid := demo.mustState(t, session)
	if mid.Instance == nil || mid.Instance.CurrentWave != 2 {
		t.Fatalf("expected boss wave, got %+v", mid.Instance)
	}

	if err := demo.killActor(session.PlayerID, mid.Instance.BossID); err != nil {
		t.Fatalf("kill boss: %v", err)
	}
	time.Sleep(120 * time.Millisecond)

	after := demo.mustState(t, session)
	if after.Instance == nil || after.Instance.Status != "victory" {
		t.Fatalf("expected instance victory, got %+v", after.Instance)
	}
	if after.Economy["gold"] <= 0 {
		t.Fatal("expected victory reward")
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./examples/demo/webmmo -run TestDemoInstanceAdvancesToBossAndCompletesVictory -count=1`

Expected: FAIL，提示当前 Demo 还没有副本波次推进或 Boss 结算。

- [ ] **Step 3: 实现最小副本小游戏编排**

```go
func (d *demoServer) refreshInstanceProgress(playerID string) error {
	instance, progress, ok := d.instanceForPlayer(playerID)
	if !ok || progress.Status != instances.StatusActive {
		return nil
	}
	if progress.CurrentWave == 1 && !d.sceneHasAliveMonster(instance.ZoneID, instance.SceneID) {
		_, err := d.runtime.AdvanceInstanceWave(instance.ID)
		return err
	}
	if progress.CurrentWave == progress.TotalWaves && progress.BossID != "" && !d.sceneActorAlive(instance.ZoneID, instance.SceneID, progress.BossID) {
		_, err := d.runtime.CompleteInstanceBoss(instance.ID, progress.BossID, economy.Reward{
			Currencies: map[string]int{"gold": 300},
		})
		return err
	}
	return nil
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./examples/demo/webmmo -run 'TestDemo(StateIncludesInstanceProgressAfterEnteringInstance|InstanceAdvancesToBossAndCompletesVictory)' -count=1`

Expected: PASS

- [ ] **Step 5: 提交当前变更**

```bash
git add examples/demo/webmmo/demo_test.go examples/demo/webmmo/demo.go examples/demo/webmmo/handlers.go
git commit -m "feat: add demo instance encounter progression"
```

### Task 3: 锁定副本失败、重置与回城关闭

**Files:**
- Modify: `examples/demo/webmmo/demo_test.go`
- Modify: `examples/demo/webmmo/demo.go`
- Modify: `examples/demo/webmmo/handlers.go`
- Test: `examples/demo/webmmo/demo_test.go`

- [ ] **Step 1: 写失败测试，要求失败后可重置，胜利后可离开**

```go
func TestDemoInstanceResetAndLeaveFlow(t *testing.T) {
	demo := newHTTPTestDemo(t)

	session := demo.mustConnect(t)
	demo.mustPostJSON(t, "/api/action/instance", map[string]string{}, session)

	if _, err := demo.runtime.FailInstanceEncounter(demo.mustInstanceID(t, session), "party_wipe"); err != nil {
		t.Fatalf("fail instance: %v", err)
	}
	time.Sleep(80 * time.Millisecond)

	failed := demo.mustState(t, session)
	if failed.Instance == nil || !failed.Instance.CanReset {
		t.Fatalf("expected resettable instance, got %+v", failed.Instance)
	}

	demo.mustPostJSON(t, "/api/action/instance/reset", map[string]string{}, session)
	reset := demo.mustState(t, session)
	if reset.Instance == nil || reset.Instance.CurrentWave != 1 {
		t.Fatalf("expected wave reset, got %+v", reset.Instance)
	}

	if err := demo.forceInstanceVictory(session.PlayerID); err != nil {
		t.Fatalf("force victory: %v", err)
	}
	demo.mustPostJSON(t, "/api/action/instance/leave", map[string]string{}, session)

	after := demo.mustState(t, session)
	if after.Player.SceneID != demoSceneID {
		t.Fatalf("expected return to field, got %s", after.Player.SceneID)
	}
	if after.Instance != nil {
		t.Fatalf("expected no active instance after leave, got %+v", after.Instance)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./examples/demo/webmmo -run TestDemoInstanceResetAndLeaveFlow -count=1`

Expected: FAIL，提示缺少 reset / leave 接口或状态未回退。

- [ ] **Step 3: 实现副本重置与关闭接口**

```go
func (d *demoServer) handleInstanceReset(w http.ResponseWriter, r *http.Request) {
	session, ok := d.requireSession(w, r)
	if !ok {
		return
	}
	instance, _, ok := d.instanceForPlayer(session.PlayerID)
	if !ok {
		writeError(w, http.StatusBadRequest, errors.New("player is not in instance"))
		return
	}
	if _, err := d.runtime.ResetInstanceEncounter(instance.ID); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./examples/demo/webmmo -run 'TestDemo(InstanceAdvancesToBossAndCompletesVictory|InstanceResetAndLeaveFlow)' -count=1`

Expected: PASS

- [ ] **Step 5: 提交当前变更**

```bash
git add examples/demo/webmmo/demo_test.go examples/demo/webmmo/demo.go examples/demo/webmmo/handlers.go
git commit -m "feat: add demo instance reset and leave flow"
```

### Task 4: 稳定场景单位顺序并补前端副本 HUD

**Files:**
- Modify: `examples/demo/webmmo/demo.go`
- Modify: `examples/demo/webmmo/static/index.html`
- Modify: `examples/demo/webmmo/static/style.css`
- Modify: `examples/demo/webmmo/static/app.js`
- Test: `examples/demo/webmmo/demo_test.go`

- [ ] **Step 1: 写失败测试，要求同场景快照中的单位顺序稳定**

```go
func TestDemoSceneActorsAreSortedDeterministically(t *testing.T) {
	demo := newHTTPTestDemo(t)

	session := demo.mustConnect(t)
	state := demo.mustState(t, session)

	ids := make([]string, 0, len(state.Scene.Actors))
	for _, actor := range state.Scene.Actors {
		ids = append(ids, actor.ActorID)
	}
	if !sort.StringsAreSorted(ids) {
		t.Fatalf("expected sorted actor ids, got %v", ids)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./examples/demo/webmmo -run TestDemoSceneActorsAreSortedDeterministically -count=1`

Expected: FAIL，提示当前快照顺序依赖 map 遍历。

- [ ] **Step 3: 用最小改动补稳定排序和副本 HUD**

```js
function renderInstancePanel() {
  const instance = stateStore.state?.instance;
  if (!instance) {
    instancePanel.innerHTML = "<strong>当前目标：野外热身</strong><span>清理野外怪物后可进入副本挑战。</span>";
    return;
  }
  instancePanel.innerHTML = `<strong>${instance.objective}</strong><span>波次 ${instance.currentWave}/${instance.totalWaves} / 状态 ${instance.status}</span>`;
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./examples/demo/webmmo -run 'TestDemo(SceneActorsAreSortedDeterministically|InstanceResetAndLeaveFlow)' -count=1`

Expected: PASS

- [ ] **Step 5: 启动 Demo 做人工验收**

Run: `go run ./examples/demo/webmmo`

Expected:
- 野外能正常移动、选怪和攻击
- 进入副本后看到目标、波次和 Boss 信息
- 清怪后 HUD 更新到 Boss 波
- 胜利后出现离开副本入口
- 失败后出现重置副本入口

### Task 5: 全量验证与文档收口

**Files:**
- Modify: `examples/demo/webmmo/README.md`
- Modify: `docs/superpowers/specs/2026-07-03-webmmo-demo-design.md`
- Modify: `docs/superpowers/plans/2026-07-03-webmmo-demo.md`

- [ ] **Step 1: 更新 README 的玩法说明**

```md
## 小游戏玩法

1. 在野外移动并熟悉选怪、普攻、火球术
2. 点击“进入副本”开始单人挑战
3. 清空第一波怪物后进入 Boss 波
4. 击杀 Boss 后获得金币奖励并离开副本
5. 团灭或脚本判负后可以原地重置再试
```

- [ ] **Step 2: 运行示例包测试**

Run: `go test ./examples/demo/webmmo -count=1`

Expected: PASS

- [ ] **Step 3: 运行全仓校验**

Run: `go test ./... && go test -race ./... && go vet ./...`

Expected: 全部通过，无新增失败。

- [ ] **Step 4: 提交收口变更**

```bash
git add examples/demo/webmmo docs/superpowers/specs/2026-07-03-webmmo-demo-design.md docs/superpowers/plans/2026-07-03-webmmo-demo.md
git commit -m "feat: turn webmmo demo into a playable mini game"
```
