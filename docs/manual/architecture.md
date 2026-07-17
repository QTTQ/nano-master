# 架构与模块边界

## 主路径

```text
nano → game → world → godot → transport
```

### nano

根包只提供常用别名和最短入口：加载内容、创建引擎、进入玩家、提交输入和构造快照。它不重新转发全部服务 API。

### game

负责内容和值规则：地图、怪物、技能、AI、掉落表、副本波次、严格 JSON 校验、内容深拷贝和小型队伍。

### world

负责固定 Tick、Scene、Actor、AOI、导航、碰撞、战斗、技能资源与冷却、AI Driver、死亡事件、掉落、副本波次和跨场景迁移。

高频状态必须留在 `world`，不要让 Scene Tick 直接等待数据库或慢服务。

### godot

负责 Envelope、登录、输入、技能、拾取、队伍、副本、权威快照、确认序号、预测、重放、插值和纠偏语义。

### transport

负责可选 TCP、HTTP 和 WebSocket 承载。它只管理连接与生命周期，不承载玩法规则。

## 可选路径

```text
app → runtime → gateway/player/world + 独立服务包
```

当游戏需要长期角色状态、邮件、背包、经济、匹配或持久化时使用这条路径。它是扩展组合层，不是 Godot 游戏的最小前置。

## 状态放置原则

- 每 Tick 变化、影响碰撞或战斗：`world.SceneActor` 或 Scene Driver。
- 内容和策划数据：`game.Content` 与外部 JSON。
- 跨场景长期状态：独立服务或玩家快照。
- 协议、预测与渲染纠偏：`godot`。
- 连接建立、关闭和重启：`transport`。

## 非目标

- 大型分布式集群治理；
- 内置运营报表或活动平台；
- 把具体游戏数值写死在 Go 运行时代码；
- 重新引入旧 `component/session/cluster` 主模型。
