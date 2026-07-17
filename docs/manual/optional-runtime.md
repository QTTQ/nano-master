# 可选 Runtime 与服务层

`app/runtime` 面向需要长期角色状态和通用服务的游戏。只使用内容、场景和 Godot 同步时，不需要接入本页能力。

## 启动

```go
application := app.New(app.Config{})
if err := application.Start(ctx); err != nil {
	log.Fatal(err)
}
defer application.Stop(context.Background())

runtime := application.Runtime()
```

`App` 只负责 Runtime 创建与生命周期串行化。业务能力通过 Runtime 或独立服务包使用。

## 手动建立世界

```go
scene := world.NewScene("field", 50*time.Millisecond)
zone := world.NewZone("game")
zone.AddScene(scene)
runtime.World().AddZone(zone)

if err := scene.Start(ctx); err != nil {
	log.Fatal(err)
}
```

## 连接玩家

```go
conn := connection.NewMemory("hero-connection")
actor, err := runtime.ConnectPlayer(conn, "hero", "game", "field")
if err != nil {
	log.Fatal(err)
}
_ = actor
```

真实 TCP/WebSocket 连接应实现 `connection.Connection`，并由 `transport` 管理网络生命周期。

## 独立服务

按需直接使用对应包：

- `inventory`、`equipment`、`warehouse`；
- `mail`、`economy`、`loot`；
- `chat`、`social`、`guild`；
- `matchmaking`、`instances`；
- `stats`、`skills`、`buffs`、`quests`、`achievements`；
- `trade`、`auction`。

这些服务不应进入高频 Scene Tick。Runtime 只负责跨服务流程、在线玩家、快照、匹配和副本协调。

## 持久化与恢复

独立服务只有在仓储读取成功后才会标记缓存已加载。首次读取失败时，查询接口返回空快照，下一次调用会继续重试；会修改状态的接口会直接返回仓储错误，不能把读取失败后的空状态当成真实存档继续写入。

正式项目应尽早验证：

- 断线重连恢复原场景和 Actor；
- 停服保存失败会向上返回；
- 资产类服务具备幂等或版本冲突处理；
- 副本和匹配的临时状态不会污染常驻地图。

可运行示例位于 `examples/demo/webmmo`。它用于展示可选服务组合，不代表最小 Godot 接入方式。
