# Nano

Nano 是一个面向 MMO 的 Go 服务端框架。它的重点不是传统的 request-handler 拼装，而是以 `Scene` 为核心的运行时和玩法模型。

当前主模型围绕以下主路径展开：

- `Connection`
- `PlayerContext`
- `SceneActor`
- `App -> Runtime -> Gateway -> World -> Zone -> Scene`

这个仓库当前主要面向下面这类游戏需求：

- PvE 战斗循环
- PvP 对抗与公会 / 队伍战斗
- 开放世界移动与区域迁移
- 需要明确运行时归属的大场景状态同步

当前运行时已经具备的能力包括：

- 场景进出、移动、攻击事件广播
- 跨场景玩家迁移
- 带版本号的 `state_sync` 事件包和场景快照
- 断线重连时重新绑定连接，而不是重建 `SceneActor`
- 可选的玩家快照仓储接入，支持连接时自动恢复、断线和停服时自动保存
- 带认证的连接 / 重连入口
- 重复登录冲突策略与心跳超时清理
- 内建匹配队列和实例场景创建
- 玩家与怪物统一 Actor 模型
- 场景 Tick Driver 扩展 AI 和环境逻辑
- 可插拔战斗解析与伤害计算
- 基于属性 / 装备 / Buff 的伤害计算、护盾命令与 DOT/HOT Tick
- 带冻结、回滚和幂等完成的交易结算
- 带卖家收益和手续费计算的拍卖结算
- 内建背包、邮件、广播服务
- 内建聊天、公会、装备、仓库和 GM 命令服务
- 运行时日志、指标、审计挂点和诊断快照
- 玩家快照 build / restore 钩子和 JSON 仓储示例
- 支持乐观保存风格的版本化玩家快照仓储接口
- 基于 `database/sql` 的 SQL 风格玩家快照仓储示例
- 可选异步玩家快照保存队列，支持断线 / 停服路径上的重试钩子
- AOI 可见性过滤
- 基础生命、伤害与死亡状态流

## 核心模型

### 网络边界

- `connection.Connection`：面向传输层的最小连接契约
- `gateway.Gateway`：把在线连接绑定到玩家
- `player.Context`：保存玩家身份和运行时位置

### 世界运行时

- `world.World`：管理全部 Zone
- `world.Zone`：组织一个区域或分片下的场景
- `world.Scene`：持有 Tick、Actor 表、命令队列和事件流
- `world.SceneActor`：玩家或实体在场景内的执行对象
- `world.Monster`：内建最小怪物实体
- `world.CombatResolver` 和 `world.DamageCalculator`：战斗扩展点
- `world.Driver`：AI、刷怪、环境逻辑的逐 Tick 扩展点

### 应用生命周期

- `app.App`：进程级入口
- `runtime.Runtime`：管理 Gateway 状态、世界状态和节点生命周期
- `Start` / `Stop` 可安全重复调用

### 玩家域服务

- `inventory.Service`：发放、消耗、计数、快照
- `equipment.Service`：穿戴、卸下、槽位、快照
- `mail.Service`：发送、已读、附件领取
- `broadcast.Service`：玩家、场景、区域、全服广播
- `social.Service`：队伍和关系骨架
- `matchmaking.Service`：排队和实例元数据
- `warehouse.Service`：存入、取出、计数、快照
- `chat.Service`：玩家、场景、队伍、公会、世界聊天
- `guild.Service`：公会成员和职位管理
- `stats.Service`：基础 / 当前属性存储
- `skills.Service`：已学习技能和快捷栏
- `buffs.Service`：激活状态效果存储
- `quests.Service`：任务状态和进度
- `achievements.Service`：长期成就进度
- `economy.Service`：钱包和奖励结算
- `loot.Service`：掉落表掷点和发放
- `trade.Service`：玩家间交易会话
- `auction.Service`：挂单、购买、取消
- `gm.Service`：GM 命令注册和执行

背包、邮件和社交服务现在都暴露了仓储挂点，因此默认内存实现可以被替换，而不需要重写运行时对外 API。

运行时同时也暴露了玩家变更和玩家快照 API，因此背包、属性、技能、位置、货币和成长数据可以作为一个玩家聚合体一起持久化。

### 接入与观测

- `auth.Authenticator`：把凭证校验接进运行时
- `runtime.ConflictPolicy`：控制重复登录行为
- `runtime.SetHeartbeatConfig(...)`：启用在线超时处理
- `runtime.SetLogger(...)`、`runtime.Metrics()`、`runtime.SetAuditSink(...)`：运维挂点
- `runtime.Diagnostics()`：返回面向热点排障的场景与连接快照

## 仓库文档导航

- [docs/get_started.md](./docs/get_started.md)：MMO 运行时快速上手
- [docs/manual/README.md](./docs/manual/README.md)：完整中文手册，面向接入方和维护者
- [docs/project_loop.md](./docs/project_loop.md)：当前 MMO 框架路线和迭代状态
- [examples/demo/mmo](./examples/demo/mmo)：最小运行时示例

## 快速示例

```go
ctx := context.Background()

a := nano.New(nano.Config{})
if err := a.Start(ctx); err != nil {
	log.Fatal(err)
}

scene := nano.NewScene("starter-field", 50*time.Millisecond)
if err := scene.Start(ctx); err != nil {
	log.Fatal(err)
}

zone := nano.NewZone("starter-zone")
zone.AddScene(scene)

runtime := a.Runtime()
runtime.World().AddZone(zone)

conn := nano.NewMemoryConnection("demo-conn")
if _, err := runtime.ConnectPlayer(conn, "hero-1", "starter-zone", "starter-field"); err != nil {
	log.Fatal(err)
}
if err := runtime.MovePlayer("hero-1", 3, 2); err != nil {
	log.Fatal(err)
}

scene.Enter(nano.NewMonster("slime-1", 6, 2, 40))
if err := runtime.AttackActor("hero-1", "slime-1", 15); err != nil {
	log.Fatal(err)
}
if err := runtime.CastSkill("hero-1", "slime-1", "fireball", 21); err != nil {
	log.Fatal(err)
}

if err := runtime.Inventory().Grant("hero-1", "potion", 3); err != nil {
	log.Fatal(err)
}

mail := nano.NewMailMessage("Welcome", "Starter rewards")
mail.Attachments = []nano.ItemStack{
	nano.NewItemStack("gold", 100),
}
if _, err := runtime.Mail().SendToPlayer("hero-1", mail); err != nil {
	log.Fatal(err)
}
if _, err := runtime.Broadcast().World("system.notice", map[string]string{"message": "server live"}); err != nil {
	log.Fatal(err)
}

metrics := runtime.Metrics().Snapshot()
log.Printf("connect_total=%d", metrics["connect_total"])
log.Printf("diagnostics=%+v", runtime.Diagnostics())
```

## 开发

Go 版本：

- `go1.25.0`

常用命令：

```bash
go test ./...
go test -race ./...
go vet ./...
```

## 许可证

[MIT License](./LICENSE)
