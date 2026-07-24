# 框架开发指南

本页只面向修改 Nano 框架本身的开发者。使用 Nano 制作游戏时，应优先阅读 [使用 Nano 开发游戏](./game_development.md)。

## 1. 模块边界

正式主路径：

```text
nano → game → world → godot → transport
```

- `nano`：少量、稳定、常用的公开入口。
- `game`：内容和值规则，不保存 Tick 状态。
- `world`：权威仿真，不等待数据库和网络。
- `godot`：协议与客户端同步语义。
- `transport`：连接和服务生命周期，不承载玩法。

可选路径：

```text
app → runtime → 独立服务包
```

不要重新引入旧 `component/session/cluster` 模型，也不要让可选服务重新成为 `nano.NewGame` 的依赖。

## 2. 新功能应该放哪里

| 新能力 | 放置位置 |
| --- | --- |
| 新地图/怪物/技能/掉落字段 | `game`，并支持 JSON 校验和深拷贝 |
| 碰撞、战斗、AOI、导航、AI Tick | `world` |
| 新客户端命令或快照字段 | `godot`，同时更新 Godot Demo |
| WebSocket/TCP 生命周期 | `transport`；WebSocket 统一使用 `NewManagedWebSocketHandler` |
| 背包、邮件、经济等长期服务 | 独立包，必要时由 `runtime` 装配 |
| 最常用的简洁入口 | 才考虑加入根包 `nano` |

## 3. 开发规则

1. 一个里程碑对应一个可以直接使用的完整能力。
2. 行为修改先写失败测试，确认失败原因正确后再实现。
3. 导出的类型、常量、变量、函数和方法必须有中文职责注释。
4. 并发、生命周期、AOI、战斗和事件分发要解释为什么这样设计。
5. 保留当前主路径仍需要的 API；开发阶段可以直接删除旧的、不合理入口，不为兼容而保留死 API。
6. 不为无法复现或没有用户影响的风格争议改造架构。

当前项目处于开发阶段，不保留旧的裸 WebSocket 入口或兼容别名。新增会话必须通过托管连接的 `Read`、`Send`、`Close`，这样限流、出站队列和指标不会被业务绕过。

仓库的具体执行约定见根目录 `AGENTS.md`。

## 4. 扩展 world

Scene Driver 必须非阻塞：

```go
type exampleDriver struct{}

func (exampleDriver) Tick(scene *world.Scene) {
	// 只做本 Tick 的内存计算和命令提交。
}
```

不要在 Driver 中：

- 查询数据库。
- 等待 HTTP/RPC。
- 阻塞重试满命令队列。
- 持有外部锁后调用未知业务回调。

## 5. 扩展协议

增加 Godot 消息时必须同时完成：

1. 在 `godot` 定义命令和校验。
2. 在 Go 会话层路由消息。
3. 在 Godot 客户端发送或处理消息。
4. 明确命令何时推进确认序号。
5. 增加断线重发和权威纠偏测试。

如果快照增加集合字段，客户端必须处理删除语义，不能只新增节点。

## 6. 测试与检查

完整检查：

```bash
make check
```

等价核心命令：

```bash
go test ./...
go test -race ./...
go vet ./...
```

修改 Godot Demo 时额外运行：

```bash
gdlint examples/demo/godot/main.gd
godot --headless --path examples/demo/godot -- --test-drop-reconcile
godot --headless --path examples/demo/godot --quit-after 5
```

## 7. 内部记录

`docs/project_loop.md` 是维护者的里程碑结果记录，不是用户手册。完成的临时设计、计划和分析文档不保留在正式 `docs` 目录中。
