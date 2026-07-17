# 参与开发

## 环境

- Go 1.25 或仓库 `go.mod` 指定版本。
- Godot 4（修改 Godot Demo 时需要）。
- 网络连接，用于首次下载 Go 模块。

## 开发约定

1. 阅读 `AGENTS.md`、[框架开发指南](./docs/framework_development.md) 和 `docs/project_loop.md`。
2. 行为修改先写失败测试，再写最小实现。
3. 导出的类型、常量、变量、函数和方法必须有中文职责注释。
4. 并发、生命周期、AOI、战斗和事件分发应解释“为什么这样设计”。
5. 主路径保持为 `nano → game → world → godot → transport`。
6. `app/runtime` 和独立服务是可选模块，不应重新占据最小入口。

## 质量检查

```bash
make check
```

等价命令：

```bash
go test ./...
go test -race ./...
go vet ./...
```

修改 Godot Demo 时还需运行：

```bash
gdlint examples/demo/godot/main.gd
godot --headless --path examples/demo/godot -- --test-drop-reconcile
godot --headless --path examples/demo/godot --quit-after 5
```

## 提交

- 从当前 `main` 创建主题分支，或按维护者明确要求直接工作。
- 每个提交只包含一个完整能力或一次明确整理。
- 提交标题使用 `<模块>: <变化>`，例如 `world: 修复跨场景冷却迁移`。
- 提交前确认工作区没有意外生成物、调试日志或缓存文件。
