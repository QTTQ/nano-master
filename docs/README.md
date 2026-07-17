# Nano 文档

这里是游戏开发者真正需要的文档入口。Nano 的核心用途是：Godot 负责画面与输入，Go 负责权威世界、战斗和多人同步。

## 我现在想做什么

| 目标 | 从这里开始 |
| --- | --- |
| 先把完整 Demo 跑起来 | [10 分钟快速开始](./quick_start.md) |
| 不安装 Godot，直接在浏览器体验 MMO 功能 | [Web MMO Demo](../examples/demo/webmmo/README.md) |
| 把自己的 Godot 客户端接到 Go | [Godot 客户端接入](./godot_client.md) |
| 开发自己的地图、怪物、技能、AI、掉落和副本 | [使用 Nano 开发游戏](./game_development.md) |
| 查某个 Go 包或公开入口 | [API 使用索引](./api_reference.md) |
| 加背包、邮件、经济、匹配或持久化 | [可选服务与 Runtime](./optional_services.md) |
| 修改 Nano 框架本身 | [框架开发指南](./framework_development.md) |

## 推荐阅读顺序

第一次使用只需要按下面三步：

1. 跑通 [快速开始](./quick_start.md) 中的 Godot Demo。
2. 阅读 [Godot 客户端接入](./godot_client.md)，理解输入序号、快照、预测和纠偏。
3. 按 [使用 Nano 开发游戏](./game_development.md) 替换内容 JSON，并逐步加入自己的规则。

`app/runtime`、邮件、拍卖等不是启动游戏必须的内容。只有确定需要长期角色状态时，再阅读可选服务文档。

## Nano 提供什么

主路径固定为：

```text
nano → game → world → godot → transport
```

- `nano`：最短创建入口。
- `game`：地图、怪物、技能、AI、掉落、副本等内容数据。
- `world`：权威 Tick、实体、碰撞、导航、战斗、AOI 和副本模拟。
- `godot`：客户端命令、权威快照、预测、插值与纠偏协议。
- `transport`：可选 WebSocket/TCP 网络承载。

Nano 不提供大型分布式 MMO 平台，也不把具体游戏数值写死在 Go 代码中。它面向单进程或小规模房间/地图服务器，足以支撑类似《英勇之地》的轻量多人玩法。

## 可运行参考

- [完整 Godot 游戏流程](../examples/demo/godot/README.md)
- [浏览器 Web MMO 与可选服务组合](../examples/demo/webmmo/README.md)
- [Demo 外部内容包](../examples/demo/godot/server/content.json)

维护者的里程碑记录位于 `docs/project_loop.md`。它不是用户使用手册，普通接入无需阅读。
