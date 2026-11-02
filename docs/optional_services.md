# 可选服务与 Runtime

只做地图、移动、战斗和 Godot 同步时，不需要 `app/runtime`。当游戏开始需要长期角色状态、邮件、经济、交易或数据库存档时，再选择本页能力。

## 1. 两种使用方式

### 直接使用独立服务

适合只需要少数能力：

```go
inventoryService := inventory.New()
economyService := economy.New(inventoryService)
mailService := mail.New(inventoryService, notifier)
```

优点是依赖清晰，不会为了一个背包系统装配全部模块。

### 使用 app/runtime 组合

适合需要在线玩家、世界、快照、背包、邮件、经济、匹配和副本统一协调的游戏：

```go
application := app.New(app.Config{})
if err := application.Start(ctx); err != nil {
	log.Fatal(err)
}
defer application.Stop(context.Background())

runtime := application.Runtime()
```

`App` 只负责创建和串行化 Runtime 生命周期，不会把所有服务方法重新转发一遍。

## 2. Runtime 中建立世界

```go
scene := world.NewScene("field", 50*time.Millisecond)
zone := world.NewZone("game")
zone.AddScene(scene)
runtime.World().AddZone(zone)

if err := scene.Start(ctx); err != nil {
	log.Fatal(err)
}
```

连接玩家：

```go
conn := connection.NewMemory("hero-connection")
actor, err := runtime.ConnectPlayer(conn, "hero", "game", "field")
if err != nil {
	log.Fatal(err)
}
_ = actor
```

真实网络连接应实现 `connection.Connection`，并由 `transport` 管理 socket 生命周期。

## 3. 选择服务

| 需求 | 包 |
| --- | --- |
| 背包和堆叠物品 | `inventory` |
| 装备栏 | `equipment` |
| 仓库 | `warehouse` |
| 货币和奖励 | `economy` |
| 邮件和附件 | `mail` |
| 场景/规则掉落 | `loot` |
| 队伍、好友和黑名单 | `social` |
| 公会 | `guild` |
| 匹配队列 | `matchmaking` |
| 副本流程状态 | `instances` |
| 属性、技能、Buff、任务、成就 | 对应同名包 |
| 玩家交易和拍卖 | `trade`、`auction` |
| 排行榜 | `leaderboard` |

这些服务不要放进高频 Scene Tick。Scene 只保存战斗所需的实时状态。

## 4. 仓储接口

大部分服务默认使用内存实现，同时提供小型 Repository 接口：

```go
type Repository interface {
	Snapshot(playerID string) (map[string]int, error)
	SaveSnapshot(playerID string, snapshot map[string]int) error
}
```

接入数据库时实现对应接口，再传给 `NewWithRepository`。

加载规则：

- 仓储读取成功后才会把玩家标记为已加载。
- 临时读取失败不会把空状态永久缓存，下一次调用会重试。
- 修改状态的 API 会返回仓储错误。
- 查询快照的 API 没有 error 返回值时，本次读取失败会返回空快照，后续调用仍会重试。

## 5. 资产安全

背包、货币、交易和拍卖属于资产路径，正式游戏至少需要：

- 请求幂等键，避免网络重试重复发奖。
- 乐观版本或事务，避免多实例同时覆盖。
- 失败补偿或可重放日志。
- 玩家断线和停服时保存失败可观察。

Nano 提供内存实现、版本仓储接口和部分补偿流程，但不会替业务决定数据库事务模型。

## 6. 什么时候不该用 Runtime

以下情况直接使用 `nano/game/world/godot/transport` 更清晰：

- 局域网或小房间动作游戏。
- 角色状态只存在于当前对局。
- 暂时不需要邮件、拍卖和长期存档。
- 正在快速验证战斗和地图玩法。

先完成游戏循环，再引入长期服务，通常比一开始装配全部系统更容易维护。
