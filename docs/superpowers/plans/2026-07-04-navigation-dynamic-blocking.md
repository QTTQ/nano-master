# Navigation Dynamic Blocking Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 为当前格子导航补齐动态占位阻挡、运行时局部重算，以及 demo 怪物复用后端寻路追击。

**Architecture:** `world.Scene` 继续作为权威移动约束入口：静态导航图仍然挂在场景上，运行时查询时再叠加活体 Actor 占位。`runtime` 不维护第二份占位状态，而是在路径跟随每个 Tick 上按场景快照检查下一步是否仍可走，不可走时即时重算。`examples/demo/webmmo` 的怪物驱动不再直线追击，而是直接使用场景导航查询最近可攻击站位。

**Tech Stack:** Go、标准库、现有 `world/runtime` Tick 模型、`world/navigation` A*

---

## File Structure

- `world/scene.go`
  - 增加“静态导航图 + 动态占位”查询入口，并让挂了导航图的场景移动命令走统一阻挡校验
- `world/scene_test.go`
  - 覆盖阻挡格、活体占位、排除自身体积后的导航查询
- `runtime/navigation_follow.go`
  - 路径任务增加目标点与局部重算逻辑
- `runtime/navigation_follow_test.go`
  - 覆盖“路径执行中前方被占后仍能绕行”这一回归
- `examples/demo/webmmo/demo.go`
  - 怪物驱动改成基于导航的追击与选站位
- `examples/demo/webmmo/demo_test.go`
  - 覆盖怪物能绕过墙体追向玩家

## Tasks

### Task 1: 场景层落地动态阻挡

- [ ] 先写失败测试，证明挂了导航图的场景会拒绝走进墙体和活体占位格
- [ ] 实现 `world.Scene` 的动态占位导航查询与统一移动校验
- [ ] 回跑 `go test ./world -run 'TestScene.*Navigation' -count=1`

### Task 2: 运行时路径跟随支持局部重算

- [ ] 先写失败测试，证明路径执行中如果下一格被占用，任务会重算而不是卡死
- [ ] 实现 `MovePlayerTo` 的占位感知寻路与 `advanceMoveTask` 局部重算
- [ ] 回跑 `go test ./runtime -run 'TestRuntimeMovePlayerTo.*' -count=1`

### Task 3: demo 怪物复用后端寻路

- [ ] 先写失败测试，证明怪物不会再对着墙空走
- [ ] 把 demo 怪物改成“找最近可攻击站位 + 取路径第一步前进”
- [ ] 回跑 `go test ./examples/demo/webmmo -run 'TestDemoMonster.*' -count=1`

### Task 4: 完整校验

- [ ] 运行 `go test ./...`
- [ ] 运行 `go test -race ./...`
- [ ] 运行 `go vet ./...`
