# M8 Godot Reliable Session Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 为 Godot 客户端提供可去重、可重连、持续同步的单玩家权威会话。

**Architecture:** `world.Scene` 在 Tick 内推进玩家命令确认序号；Demo 会话层持有连接代次和玩家状态，并以固定频率构造 AOI 快照；Godot 客户端在登录快照后重发未确认移动。

**Tech Stack:** Go、Godot 4 GDScript、WebSocket、JSON。

---

### Task 1: 权威场景序号

**Files:**
- Modify: `world/scene.go`
- Test: `world/scene_test.go`

- [ ] 写入失败测试：带序号移动在 Tick 前不确认、Tick 后确认、重复和倒序输入被拒绝、无效移动仍被确认。
- [ ] 运行 `go test ./world -run 'TestSceneSequenced'`，确认因 API 尚不存在而失败。
- [ ] 增加场景已接受/已结算序号状态和带序号移动、攻击入口。
- [ ] 运行 `go test ./world -run 'TestSceneSequenced'`，确认通过。

### Task 2: 单玩家连接所有权

**Files:**
- Modify: `examples/demo/godot/server/session.go`
- Modify: `examples/demo/godot/server/main.go`
- Test: `examples/demo/godot/server/session_test.go`

- [ ] 写入失败测试：新连接代次使旧连接失效，会话并发快照和背包访问安全。
- [ ] 运行 `go test ./examples/demo/godot/server -run 'TestPlayerSession'`，确认失败。
- [ ] 为玩家会话增加锁、连接代次、取消函数和权威确认序号。
- [ ] 运行目标测试，确认通过。

### Task 3: 持续 AOI 快照

**Files:**
- Modify: `examples/demo/godot/server/main.go`
- Test: `examples/demo/godot/server/main_test.go`

- [ ] 写入失败测试：登录后不发送命令也能收到后续快照，重复序号不会重复移动。
- [ ] 运行目标测试并确认失败原因符合预期。
- [ ] 增加 100ms 快照循环、串行 WebSocket 写入和按权威序号等待逻辑。
- [ ] 运行 Demo 服务测试，确认通过。

### Task 4: Godot 重连预测恢复

**Files:**
- Modify: `examples/demo/godot/main.gd`
- Modify: `examples/demo/godot/README.md`

- [ ] 增加等待登录快照状态，只在收到恢复快照后重发未确认移动。
- [ ] 使用 `gdlint examples/demo/godot/main.gd` 校验脚本。
- [ ] 使用 Godot 4 无窗口加载和运行项目。

### Task 5: 里程碑验证

**Files:**
- Modify: `docs/project_loop.md`

- [ ] 运行 `go test ./...`。
- [ ] 运行 `go test -race ./...`。
- [ ] 运行 `go vet ./...`。
- [ ] 更新 M8 状态、风险与下一里程碑。
