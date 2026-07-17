# Game Engine Hardening Loop Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 修复全项目复审确认的权威掉落、状态迁移、移动、网络、Godot、内容包和可选 App 生命周期问题。

**Architecture:** 每个问题在所属模块内收口；`world` 产生权威事件和状态，Demo 只消费，`transport` 管理连接，`game` 提供严格内容值。

**Tech Stack:** Go、Godot 4 GDScript、WebSocket、JSON。

---

### Task 1: M13 权威掉落

**Files:** `world/entity.go`、`world/actor.go`、`world/event.go`、`world/configured_drop.go`、`examples/demo/godot/server/main.go` 及对应测试。

- [x] 失败测试：重复攻击死亡怪物不能再次掉落，副本 Boss 使用自己的模板掉落表。
- [x] 怪物 Actor 与死亡事件保留 TemplateID。
- [x] Demo 和通用驱动只消费死亡事件生成掉落。
- [x] 运行 world 与 Godot server 测试并提交。

### Task 2: M14 状态迁移

**Files:** `world/actor.go`、`world/skill.go`、`world/scene.go`、Godot server 会话文件及测试。

- [x] 失败测试：切图前后的生命、资源、冷却和存活状态一致。
- [x] 增加场景 Actor 状态快照与迁移入口。
- [x] 副本进入/返回按目标地图合法出生格迁移。
- [x] 运行目标测试并提交。

### Task 3: M15 移动与背压

**Files:** `world/scene.go`、AI/运行时调用点及测试。

- [x] 失败测试：无导航地图拒绝超长位移；全部队列入口在满载时返回错误。
- [x] 统一非阻塞入队函数和错误返回。
- [x] 更新调用方处理策略并提交。

### Task 4: M16 网络生命周期

**Files:** `transport/ws_server.go`、`transport/websocket_handler.go`、`transport/tcp_server.go` 及测试。

- [x] 失败测试：Stop 关闭活动 WebSocket；WS 可重启；TCP handler 返回后连接关闭。
- [x] 管理连接、处理协程和每次启动的 HTTP Server。
- [x] 运行 transport race 测试并提交。

### Task 5: M17 Godot 掉落纠偏

**Files:** `examples/demo/godot/main.gd`、README。

- [x] 使用真实 Godot 验收复现幽灵掉落。
- [x] 以快照集合删除缺失节点，服务端确认前不乐观删除。
- [x] 运行 gdlint 和 Godot 4 验收并提交。

### Task 6: M18 严格内容包

**Files:** `game/content.go`、`engine.go`、`world/instance_manager.go` 及测试。

- [x] 失败测试：未知 JSON 字段报错，外部修改原始 Content 不影响 Engine/InstanceManager。
- [x] 严格 Decoder 与深拷贝实现。
- [x] 运行 game、root、world 测试并提交。

### Task 7: M19 App 生命周期

**Files:** `app/app.go`、`app/app_test.go`。

- [x] 失败 race 测试：零值 App 并发 Runtime/Start/Stop/Done。
- [x] 统一 Runtime 初始化和同步读取。
- [x] 运行 app race 测试并提交。

### Task 8: 全量验收

- [ ] `go test ./...`
- [ ] `go test -race ./...`
- [ ] `go vet ./...`
- [ ] `gdlint` 与真实 Godot 双客户端验收。
- [ ] 标记 M13–M19 全部完成。
