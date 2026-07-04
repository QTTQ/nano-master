# Runtime 生命周期根上下文 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 让 `Runtime.Start(ctx)` 真正成为运行时托管工作的根生命周期，并让托管实例场景随外部上下文取消退出。

**Architecture:** 修改 `runtime.Start(ctx)` 的根上下文来源，只收口运行时自己托管的后台循环与实例场景生命周期。保留 `Stop()` 作为显式停服收尾入口，不改 `world.Scene` 的独立生命周期模型。

**Tech Stack:** Go 1.25、`context`、现有 `runtime/world/matchmaking` 测试框架

---

### Task 1: 补运行时根上下文取消的失败测试

**Files:**
- Modify: `runtime/runtime_test.go`
- Test: `runtime/runtime_test.go`

- [ ] **Step 1: 写失败测试，覆盖托管实例场景随 Start(ctx) 取消退出**

```go
func TestRuntimeStartContextCancelStopsManagedInstanceScene(t *testing.T) {
    r := rt.New()
    lobby := world.NewScene("lifecycle-root-lobby", 10*time.Millisecond)
    template := world.NewScene("lifecycle-root-template", 10*time.Millisecond)
    zone := world.NewZone("lifecycle-root-zone")
    zone.AddScene(lobby)
    zone.AddScene(template)
    r.World().AddZone(zone)

    ctx, cancel := context.WithCancel(context.Background())
    if err := r.Start(ctx); err != nil {
        t.Fatalf("start runtime: %v", err)
    }
    defer r.Stop(context.Background())
    if err := lobby.Start(ctx); err != nil {
        t.Fatalf("start lobby: %v", err)
    }
    if err := template.Start(ctx); err != nil {
        t.Fatalf("start template: %v", err)
    }

    if _, err := r.ConnectPlayer(connection.NewMemory("lifecycle-root-player"), "lifecycle-root-player", "lifecycle-root-zone", "lifecycle-root-lobby"); err != nil {
        t.Fatalf("connect player: %v", err)
    }

    instance, err := r.CreateInstance("lifecycle-root-zone", "lifecycle-root-template", []string{"lifecycle-root-player"})
    if err != nil {
        t.Fatalf("create instance: %v", err)
    }
    instanceScene := r.World().Scene("lifecycle-root-zone", instance.SceneID)
    if instanceScene == nil {
        t.Fatalf("expected instance scene")
    }

    time.Sleep(40 * time.Millisecond)
    before := instanceScene.TickCount()
    if before == 0 {
        t.Fatalf("expected managed instance scene to tick before cancellation")
    }

    cancel()

    select {
    case _, ok := <-instanceScene.Events():
        if ok {
            t.Fatalf("expected managed instance scene events to close after runtime root context cancel")
        }
    case <-time.After(200 * time.Millisecond):
        t.Fatalf("timed out waiting for managed instance scene events to close")
    }

    time.Sleep(40 * time.Millisecond)
    after := instanceScene.TickCount()
    if after != before {
        t.Fatalf("expected managed instance scene ticks to stop after cancellation, before=%d after=%d", before, after)
    }
}
```

- [ ] **Step 2: 运行单测，确认红灯**

Run: `go test ./runtime -run TestRuntimeStartContextCancelStopsManagedInstanceScene -count=1`
Expected: FAIL，因为当前 `Start(ctx)` 没有把传入 `ctx` 作为根上下文。

- [ ] **Step 3: 补幂等保护测试，覆盖 ctx cancel 后 Stop 仍安全**

```go
func TestRuntimeStopRemainsSafeAfterStartContextCancel(t *testing.T) {
    r := rt.New()
    ctx, cancel := context.WithCancel(context.Background())
    if err := r.Start(ctx); err != nil {
        t.Fatalf("start runtime: %v", err)
    }

    cancel()

    if err := r.Stop(context.Background()); err != nil {
        t.Fatalf("stop after start context cancel: %v", err)
    }
    if err := r.Stop(context.Background()); err != nil {
        t.Fatalf("second stop after start context cancel: %v", err)
    }
}
```

- [ ] **Step 4: 运行单测，确认当前行为边界**

Run: `go test ./runtime -run 'TestRuntime(StartContextCancelStopsManagedInstanceScene|StopRemainsSafeAfterStartContextCancel)' -count=1`
Expected: 第一条失败，第二条保持通过或一起暴露问题。

- [ ] **Step 5: 提交前暂不 commit，继续最小实现**

不提交，直接进入 Task 2，保持一次 TDD 闭环。

### Task 2: 收口 runtime 根上下文实现

**Files:**
- Modify: `runtime/runtime.go`
- Test: `runtime/runtime_test.go`

- [ ] **Step 1: 最小修改 Start(ctx) 根上下文来源**

```go
if ctx == nil {
    ctx = context.Background()
}
r.sceneRootCtx, r.sceneRootCancel = context.WithCancel(ctx)
```

保留原有 `sceneRootCancel` 替换逻辑和 `started/stopped/done` 管理逻辑不变。

- [ ] **Step 2: 补中文备注，说明根上下文职责**

在 `Start(ctx)` 附近补一段中文备注，明确：

```go
// sceneRootCtx 表示运行时托管工作的根生命周期。
// 心跳、匹配和通过运行时托管启动的实例场景都从这里继续派生；
// 业务手动启动的场景不在这条生命周期边界内。
```

- [ ] **Step 3: 运行目标单测，确认转绿**

Run: `go test ./runtime -run 'TestRuntime(StartContextCancelStopsManagedInstanceScene|StopRemainsSafeAfterStartContextCancel)' -count=1`
Expected: PASS

- [ ] **Step 4: 回归现有匹配/实例相关测试**

Run: `go test ./runtime -run 'TestRuntime(MatchmakeCreatesInstanceSceneAndTransfersPlayers|CreatePartyInstanceTransfersWholeParty|TransferPartyMovesMembersOutTogether)' -count=1`
Expected: PASS

- [ ] **Step 5: 提交**

```bash
git add runtime/runtime.go runtime/runtime_test.go docs/superpowers/specs/2026-07-02-runtime-lifecycle-root-context-design.md docs/superpowers/plans/2026-07-02-runtime-lifecycle-root-context.md
git commit -m "fix: align runtime lifecycle with start context"
```

### Task 3: 完整验证

**Files:**
- Modify: `runtime/runtime.go`
- Modify: `runtime/runtime_test.go`

- [ ] **Step 1: 运行包级测试**

Run: `go test ./runtime -count=1`
Expected: PASS

- [ ] **Step 2: 运行全量测试**

Run: `go test ./...`
Expected: PASS

- [ ] **Step 3: 运行竞态测试**

Run: `go test -race ./...`
Expected: PASS

- [ ] **Step 4: 运行静态检查**

Run: `go vet ./...`
Expected: 无输出

- [ ] **Step 5: 若验证失败，仅修本轮生命周期范围内问题**

如果有失败，只允许修复：
- `runtime.Start(ctx)` 根上下文来源
- 托管实例场景退出行为
- `Stop()` 幂等收尾

不顺手扩展到事件背压、连接发送失败策略或接入层改造。
