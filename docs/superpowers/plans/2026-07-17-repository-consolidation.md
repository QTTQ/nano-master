# Repository Consolidation Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 清理过期代码和文档，建立中文公开 API 注释守卫，并完成主引擎与可选模块的证据化缺陷复审。

**Architecture:** 正式文档围绕 `nano → game → world → godot → transport` 重建，可选 `app/runtime` 独立说明。代码整理以编译、引用、静态分析和测试四类证据为准；行为修改全部使用 TDD。

**Tech Stack:** Go 1.25、Go AST、staticcheck、Godot 4、GDScript。

---

### Task 1: M20 文档与构建入口收口

**Files:** `README.md`、`CONTRIBUTING.md`、`Makefile`、`docs/`。

- [x] 删除已完成的历史 `docs/superpowers` 文件，只保留本轮设计与计划。
- [x] 重写 `docs/get_started.md`，仅使用当前 `nano.NewGame`、`game/world/godot/transport` API。
- [x] 收口 `docs/manual` 为架构、API、扩展和可选 Runtime 四类文档。
- [x] 修复 `CONTRIBUTING.md` 的 Go 版本、分支、质量检查和中文注释规则。
- [x] 删除不存在的 `cluster` proto 构建目标，增加 `test/race/vet/check`。
- [x] 用文本扫描确认正式文档不再引用已删除根 API。
- [x] 运行 `go test ./...`、`go test -race ./...`、`go vet ./...` 并提交。

### Task 2: M21 中文公开 API 注释守卫

**Files:** 新增 `api_comments_test.go`，修改审计命中的生产 Go 文件。

- [x] 先写 AST 失败测试，扫描导出类型、值、函数和方法的中文注释。
- [x] 运行目标测试，确认当前 64 个缺口失败。
- [x] 为 `nano` 别名、Godot 消息常量、Runtime 同步 API、示例接口实现等补中文职责注释。
- [x] 重新运行守卫并确保无缺口。
- [x] 运行全量 test/race/vet 并提交。

### Task 3: M22 静态无用代码与依赖整理

**Files:** `runtime/`、`godot/codec.go`、`loot/`、`mail/`、`trade/`、`storage/`、`go.mod`、`go.sum`。

- [x] 以当前 staticcheck 输出作为失败验收：2 个 U1000、1 个 SA4006 和复制循环告警；ST1005 已在 M21 收口。
- [x] 删除两个私有未使用实现，修复无效测试变量。
- [x] 用切片复制替代无意义逐项 append 循环，保持深拷贝语义。
- [x] 运行 `go mod tidy`，确认 `go mod tidy -diff` 无输出。
- [x] 修复 race 验收发现的旧 MoveTo 任务在副本重置后复活问题。
- [x] 运行 staticcheck、test/race/vet 并提交。

### Task 4: M23 主路径模块复审

**Files:** `engine.go`、`game/`、`world/`、`godot/`、`transport/` 及测试。

- [x] 逐模块核对公开文档、错误处理、nil/非法输入、生命周期和并发边界。
- [x] 每个确认问题先补最小失败测试，再实现单一修复。
- [x] 不修改只有风格争议、没有复现或没有用户影响的代码。
- [x] 完成主路径目标测试和全量 test/race/vet/staticcheck。
- [x] 提交主路径复审结果。

### Task 5: M24 可选 Runtime 与服务复审

**Files:** `app/`、`runtime/`、独立服务包及测试。

- [x] 核对 `app/runtime` 只作为可选装配，不重新进入根包依赖。
- [x] 检查生命周期、快照、资产结算和服务返回值中的确认缺陷。
- [x] 只对可复现问题执行 TDD 修复。
- [x] 运行服务目标测试和全量 test/race/vet/staticcheck。
- [x] 提交可选模块复审结果。

### Task 6: 最终验收

- [x] `go test ./...`
- [x] `go test -race ./...`
- [x] `go vet ./...`
- [x] `/tmp/nano-tools/staticcheck ./...`
- [x] `go mod tidy -diff` 无输出。
- [x] 中文 API 注释守卫通过。
- [x] `gdlint`、Godot 掉落自测、主场景和双客户端 AOI 验收通过。
- [x] 更新 `docs/project_loop.md`，标记 M20–M24 完成。
