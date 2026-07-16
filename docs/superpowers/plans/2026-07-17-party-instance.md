# M10 Party Instance Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 提供按队伍共享、受容量限制、可恢复和回收的小型多人副本。

**Architecture:** `world.InstanceManager` 管理队伍到 `InstanceRun` 的映射；Demo 会话只负责玩家迁移和协议响应；`game.Party` 提供稳定 ID 与成员查询。

**Tech Stack:** Go、内存状态、现有 world Tick。

---

### Task 1: 实例管理器

**Files:**
- Create: `world/instance_manager.go`
- Test: `world/configured_instance_test.go`

- [ ] 写失败测试覆盖共享、容量、幂等、不同队伍隔离和空实例回收。
- [ ] 实现并发安全的 Join、Leave、Members 和 Run。
- [ ] 运行 world 目标测试。

### Task 2: 队伍查询

**Files:**
- Modify: `game/party.go`
- Test: `game/party_test.go`

- [ ] 写失败测试覆盖 ID 和成员查询。
- [ ] 增加只读 API 并验证并发安全。

### Task 3: Demo 多人副本迁移

**Files:**
- Modify: `examples/demo/godot/server/main.go`
- Modify: `examples/demo/godot/server/session.go`
- Test: `examples/demo/godot/server/main_test.go`

- [ ] 写两个 WebSocket 玩家进入同一副本的失败测试。
- [ ] 接入 InstanceManager、队伍成员校验和返回清理。
- [ ] 验证重连继续恢复共享副本。

### Task 4: 完整验证

- [ ] 运行 `go test ./...`。
- [ ] 运行 `go test -race ./...`。
- [ ] 运行 `go vet ./...`。
- [ ] 更新 M10 状态并进入 M11。
