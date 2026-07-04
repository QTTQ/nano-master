# 存储分片与保存编排实施计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 为通用游戏后端框架补齐可替换的分片快照仓储与分阶段保存编排，让运行时在多节点和真实数据库场景下具备更稳的玩家落盘路径。

**Architecture:** 继续以 `runtime` 作为对外装配入口，把“如何路由到哪个仓储”放进独立的 `storage/shardrepo`，把“保存前后如何协调多个外部参与方”放进 `runtime` 的保存编排器。运行时只依赖最小接口，不绑定具体数据库、消息队列或分布式事务中间件。

**Tech Stack:** Go 1.25、标准库 `maps`/`slices`、现有玩家快照仓储接口、`go test ./...`、`go test -race ./...`、`go vet ./...`

---

### Task 1: 补齐分片仓储测试

**Files:**
- Create: `storage/shardrepo/repository_test.go`
- Modify: `runtime/runtime_test.go`

- [ ] **Step 1: 写分片路由失败测试**

```go
func TestPlayerSnapshotRepositoryRoutesSaveAndLoadByShard(t *testing.T) {
	// 路由到不同 shard，断言 load/save 落到对应底层仓储。
}
```

- [ ] **Step 2: 运行目标测试，确认当前仓库还没有该能力**

Run: `go test ./storage/shardrepo ./runtime`
Expected: FAIL，提示 `storage/shardrepo` 不存在或缺少分片保存能力

- [ ] **Step 3: 再写运行时保存编排失败测试**

```go
func TestRuntimeSnapshotSaveCoordinatorRunsPrepareThenCommit(t *testing.T) {
	// 断言运行时保存时会先 prepare，再保存权威快照，最后 commit。
}
```

- [ ] **Step 4: 运行目标测试，确认保存编排当前不存在**

Run: `go test ./runtime`
Expected: FAIL，提示缺少保存编排接口或行为不符合断言

### Task 2: 实现分片仓储

**Files:**
- Create: `storage/shardrepo/repository.go`
- Modify: `nano.go`

- [ ] **Step 1: 实现最小分片路由接口与仓储包装器**

```go
type PlayerSnapshotShardRouter interface {
	RoutePlayerSnapshotShard(playerID string) (string, error)
}
```

- [ ] **Step 2: 提供简单可复用的函数适配器与取模路由器**

```go
type PlayerSnapshotShardRouterFunc func(playerID string) (string, error)
type ModuloPlayerSnapshotShardRouter struct { /* ... */ }
```

- [ ] **Step 3: 实现分片仓储的 Load / Save / SaveVersioned**

```go
func (r *PlayerSnapshotRepository) SaveVersioned(...) (rt.PlayerSnapshot, error) {
	// 先 route，再转发到目标 shard 仓储。
}
```

- [ ] **Step 4: 导出根包简单 API**

Run: `go test ./storage/shardrepo`
Expected: PASS

### Task 3: 实现运行时分阶段保存编排

**Files:**
- Create: `runtime/player_snapshot_save_coordinator.go`
- Modify: `runtime/player_snapshot.go`
- Modify: `runtime/runtime.go`
- Modify: `nano.go`

- [ ] **Step 1: 定义保存请求、阶段参与方和协调器接口**

```go
type PlayerSnapshotSaveStage interface {
	PreparePlayerSnapshotSave(context.Context, PlayerSnapshotSaveRequest) error
	CommitPlayerSnapshotSave(context.Context, PlayerSnapshotSaveResult) error
	RollbackPlayerSnapshotSave(context.Context, PlayerSnapshotSaveRequest) error
}
```

- [ ] **Step 2: 实现默认的分阶段协调器**

```go
func (c *StagedPlayerSnapshotSaveCoordinator) SavePlayerSnapshot(...) (PlayerSnapshot, error) {
	// prepare -> save repo -> commit
}
```

- [ ] **Step 3: 把运行时保存路径接到协调器**

```go
func (r *Runtime) SetPlayerSnapshotSaveCoordinator(coordinator PlayerSnapshotSaveCoordinator)
```

- [ ] **Step 4: 补中文备注并保证不破坏现有简单仓储用法**

Run: `go test ./runtime`
Expected: PASS

### Task 4: 完整验证与文档推进

**Files:**
- Modify: `docs/general_backend_loop.md`
- Modify: `docs/storage_loop.md`

- [ ] **Step 1: 运行全量验证**

Run: `go test ./...`
Expected: PASS

- [ ] **Step 2: 运行竞态验证**

Run: `go test -race ./...`
Expected: PASS

- [ ] **Step 3: 运行静态检查**

Run: `go vet ./...`
Expected: PASS

- [ ] **Step 4: 更新 loop 文档中的当前状态与下一默认里程碑**

```md
- 当前已完成：生产级分片仓储与跨节点保存编排
- 下一默认里程碑：技能前摇、施法阶段与更复杂的战斗状态机
```
