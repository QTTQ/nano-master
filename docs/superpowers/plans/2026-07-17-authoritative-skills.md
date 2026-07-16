# M9 Authoritative Skills Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 在权威 Tick 中完整执行技能所有权、射程、目标、冷却、资源和伤害规则。

**Architecture:** `game` 定义和校验技能内容；`world.Scene` 保存 Actor 技能状态并在 Tick 内裁定技能；`godot` 只适配技能意图和同步玩家资源。

**Tech Stack:** Go、JSON、Godot 协议。

---

### Task 1: 技能内容规则

**Files:**
- Modify: `game/content.go`
- Test: `game/content_test.go`

- [ ] 先写失败测试覆盖非法射程、冷却、资源、目标类型和玩家技能引用。
- [ ] 运行 `go test ./game -run 'TestContentValidate.*Skill'` 确认失败。
- [ ] 增加技能规则和玩家默认内容，并实现校验。
- [ ] 运行目标测试确认通过。

### Task 2: 权威 Tick 技能状态

**Files:**
- Modify: `world/scene.go`
- Create: `world/skill.go`
- Test: `world/scene_test.go`

- [ ] 先写失败测试覆盖所有权、射程、阵营、资源和冷却。
- [ ] 增加 Actor 技能状态、配置入口和 Tick 技能命令。
- [ ] 保证失败技能也推进序号确认。
- [ ] 运行 `go test ./world -run 'TestSceneAuthoritativeSkill'`。

### Task 3: Godot 与内容装配

**Files:**
- Modify: `godot/world_adapter.go`
- Modify: `godot/protocol.go`
- Modify: `examples/demo/godot/server/main.go`
- Modify: `examples/demo/godot/server/content.json`
- Test: `godot/world_adapter_test.go`
- Test: `examples/demo/godot/server/main_test.go`

- [ ] 先写失败测试证明非法技能由 Tick 拒绝且快照同步资源。
- [ ] Godot 技能意图改用场景权威技能命令。
- [ ] 登录和副本迁移时按内容配置玩家技能状态。
- [ ] 更新 Demo 内容和快照。

### Task 4: AI 共用规则

**Files:**
- Modify: `world/configured_ai.go`
- Modify: `world/configured_instance.go`
- Test: `world/configured_ai_test.go`

- [ ] 写入 AI 冷却和射程失败测试。
- [ ] AI 改用统一技能命令并配置怪物技能所有权。
- [ ] 运行 world 测试。

### Task 5: 验证

- [ ] 运行 `go test ./...`。
- [ ] 运行 `go test -race ./...`。
- [ ] 运行 `go vet ./...`。
- [ ] 更新 M9 状态并进入 M10。
