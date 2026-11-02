# Nano

Nano 是一个以 Godot 为主要客户端、以 Go 执行权威模拟的轻量多人游戏引擎框架。

它适合开放地图、动作战斗、怪物掉落、组队和小型副本等 MMO/RPG 玩法，目标规模接近《英勇之地》这一类游戏；不追求大型分布式平台治理。

## 从这里开始

- 第一次运行项目：[10 分钟快速开始](./docs/quick_start.md)
- 不安装 Godot，直接运行浏览器 MMO 示例：[Web MMO Demo](./examples/demo/webmmo/README.md)
- 接入自己的 Godot 客户端：[Godot 客户端接入](./docs/godot_client.md)
- 复制 Godot SDK：[sdk/godot](./sdk/godot/README.md)
- 接入 Cocos Creator 或普通 Web 前端：[TypeScript SDK](./sdk/cocos/README.md)
- 配置连接治理和监控：[网络传输治理](./docs/transport.md)
- 开发地图、怪物、技能、AI、掉落和副本：[使用 Nano 开发游戏](./docs/game_development.md)
- 验证集群/分布式链路：[`go run ./examples/cluster`](./docs/roadmap_and_gaps.md#1-集群与分布式)
- 验证存储与数据库链路：[`go run ./examples/storage`](./docs/roadmap_and_gaps.md#2-存储与数据库)
- 了解能力边界和规划方向：[能力缺口与规划方向](./docs/roadmap_and_gaps.md)
- 全部文档导航：[Nano 文档](./docs/README.md)

## 主路径

`nano → game → world → godot → transport`

- `nano`：少量稳定的创建与启动入口。
- `game`：JSON 内容定义、规则校验、队伍模型。
- `world`：固定 Tick、场景、实体、AOI、碰撞、导航、战斗、AI、掉落和副本波次。
- `godot`：登录、输入、技能、拾取、组队、副本、快照、预测、插值与纠偏协议。
- `transport`：可选 TCP/HTTP/WebSocket 承载。

`runtime` 和各独立服务包仍可用于需要邮件、背包、经济、匹配等能力的游戏，但不再占据最小接入主路径。

## Godot Demo

启动 Go 权威服务：

```bash
go run ./examples/demo/godot/server
```

使用 Godot 4 打开：

```text
examples/demo/godot/project.godot
```

Demo 覆盖：

- 登录与 WebSocket 自动重连
- 大地图权威移动
- 客户端预测、确认序号、重放纠偏和渲染插值
- AOI 实体同步
- 技能攻击、怪物死亡和内容配置掉落
- 靠近拾取与背包快照
- 2–8 人轻量队伍
- 配置化副本、唯一怪物实例、波次推进和完成状态

操作：方向键移动，空格攻击，`E` 拾取，`G` 加入队伍，`I` 进入副本。

## 内容驱动

示例内容位于：

```text
examples/demo/godot/server/content.json
```

地图尺寸、AOI、阻挡格、出生点、怪物、技能射程/冷却/资源/目标规则、掉落表和副本波次都由 JSON 定义。框架启动时会校验重复 ID、非法数值和错误引用。

```go
content, err := nano.LoadContent(data)
if err != nil {
	log.Fatal(err)
}

field, _ := content.Map("field")
scene, err := world.NewSceneFromMapContent(field, 50*time.Millisecond)
```

## 最小 Go 接入

下面代码放在已有生命周期 `ctx` 的启动函数中；完整可运行的 `main.go` 见 [10 分钟快速开始](./docs/quick_start.md)。

```go
content, err := nano.LoadContent(data)
if err != nil {
	log.Fatal(err)
}
engine, err := nano.NewGame(content, 50*time.Millisecond)
if err != nil {
	log.Fatal(err)
}
if _, err := engine.EnterPlayer("field", "hero"); err != nil {
	log.Fatal(err)
}
if err := engine.Start(ctx); err != nil {
	log.Fatal(err)
}
defer engine.Stop()
```

`nano.NewGame` 只装配内容、权威世界和 Godot 协议。邮件、经济、拍卖等能力需要时显式导入对应独立包；完整可选服务装配可以使用 `app` 和 `runtime`，但不会进入根包依赖。

## 质量检查

```bash
make check
```

使用 Nano 制作游戏时从 [docs/README.md](./docs/README.md) 开始。
修改 Nano 框架本身时阅读 [框架开发指南](./docs/framework_development.md) 和 [CONTRIBUTING.md](./CONTRIBUTING.md)。

## License

[MIT License](./LICENSE)
