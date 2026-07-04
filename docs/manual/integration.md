# 接入与启动

## 本章边界

这一章统一回答两类问题：

- **如何把框架最小成本地启动起来，并让玩家进到一张已存在的场景里**
- **一个真实 MMO 项目通常按什么顺序把启动、玩家接入、快照、副本和观测接起来**

如果你要看的不是最小启动，而是别的问题，优先跳到：

- 公开入口位置：[`api-reference.md`](./api-reference.md)
- 快照、重连、停服：[`persistence-and-recovery.md`](./persistence-and-recovery.md)
- 运维、诊断、停服顺序：[`operations-and-debugging.md`](./operations-and-debugging.md)
- 按场景套用接法：[`recipes.md`](./recipes.md)

## 1. 最小启动流程

最小接入路径如下：

1. 创建 `app.App`
2. `Start(ctx)`
3. 创建并启动 `Scene`
4. 把 `Scene` 放进 `Zone`
5. 把 `Zone` 注册到 `Runtime.World()`
6. 通过 `ConnectPlayer(...)` 接入玩家

示例见 [examples/demo/mmo/main.go](../../examples/demo/mmo/main.go)。

## 2. 创建应用与运行时

```go
ctx := context.Background()

a := nano.New(nano.Config{})
if err := a.Start(ctx); err != nil {
	log.Fatal(err)
}
defer a.Stop(context.Background())

r := a.Runtime()
```

这里的几个关键点：

- `App` 是业务默认入口
- `Runtime` 是真正承载在线状态、世界状态和服务层的对象
- `Start(ctx)` 现在会把传入 `ctx` 作为运行时托管工作的根生命周期

## 3. 创建世界、区域和场景

```go
scene := nano.NewScene("starter-field", 50*time.Millisecond)
if err := scene.Start(ctx); err != nil {
	log.Fatal(err)
}

zone := nano.NewZone("starter-zone")
zone.AddScene(scene)

r.World().AddZone(zone)
```

使用建议：

- `World`：整个进程内的世界根
- `Zone`：一个区域、一个分片、一个副本组或一组逻辑地图
- `Scene`：真正跑 Tick 的仿真单元

### 手动启动场景 vs 运行时托管场景

普通主城、野外场景通常由业务直接 `scene.Start(ctx)`。

副本实例场景则通常由 `Runtime` 在匹配 / 创建实例流程中托管创建与启动。

不要把两类场景混为同一种生命周期来源：

- 业务手动场景：业务自己负责上下文与启停
- 托管实例场景：运行时负责其根生命周期

## 4. 接入玩家

### 直接接入

```go
conn := nano.NewMemoryConnection("demo-conn")
actor, err := r.ConnectPlayer(conn, "hero-1", "starter-zone", "starter-field")
if err != nil {
	log.Fatal(err)
}
_ = actor
```

这一步内部会完成：

- 连接绑定到玩家
- 玩家位置绑定到 `Zone/Scene`
- 在目标场景创建 `SceneActor`
- 建立场景事件泵

### 带鉴权接入

如果你已经有鉴权入口，推荐走：

- `ConnectAuthenticatedPlayer(...)`
- `ReconnectAuthenticatedPlayer(...)`

这样接入层可以把令牌校验与进入运行时串成统一路径。

## 5. 断线、重连与冲突连接

### 断线

运行时提供：

- `DisconnectPlayer(playerID)`
- 心跳超时自动断线：`SetHeartbeatConfig(timeout, interval)`

### 重连

运行时提供：

- `ReconnectPlayer(conn, playerID)`
- `ReconnectAuthenticatedPlayer(...)`

重连不会重新创建玩家 Actor，而是复用现有场景状态并下发权威快照。

### 冲突连接

同一玩家重复接入时，可通过：

- `SetConflictPolicy(...)`

控制是替换旧连接还是拒绝新连接。

## 6. 基础场景命令

运行时常用入口：

- `MovePlayer(playerID, dx, dy)`
- `AttackActor(attackerID, targetID, damage)`
- `CastSkill(attackerID, targetID, skillID, damage)`

这些入口不会直接在外部改状态，而是把动作交给场景命令流或统一结算入口。

这保证了：

- 状态更新时序清晰
- 事件广播统一
- 以后扩展技能、Buff、控制、AOI、战斗快照时不需要改业务调用方式

## 7. 怪物、AI 和场景驱动

怪物使用统一 Actor 模型：

```go
scene.Enter(nano.NewMonster("slime-1", 6, 2, 40))
```

AI、刷怪、环境逻辑通过 `Driver` 挂进场景 Tick：

```go
type monsterDriver struct{}

func (d *monsterDriver) Tick(scene *nano.Scene) {
	// 自定义刷怪、巡逻、追击、环境逻辑
}

scene.AddDriver(&monsterDriver{})
```

何时用 `Driver`：

- 周期刷怪
- 简单巡逻 / 追击
- 周期伤害 / 环境效果
- 副本阶段检查

何时不要把逻辑塞进 `Driver`：

- 长期存储
- 全局服务编排
- 跟场景高频 Tick 无关的慢流程

## 8. AOI、事件流与状态同步

### AOI

场景支持：

- `SetAOIRadius(radius)`

用于控制观察范围过滤。

### 事件流

场景暴露：

- `Events()`
- `RecentEventsAfter(...)`
- `Snapshot()`

运行时会把场景事件包装成统一 `state_sync` 输出。

### 使用建议

- 自己写接入层时，不要再绕过运行时自己广播一套地图事件
- 直接消费运行时下发的同步包即可
- 纠偏、回放和重连以权威快照为准

## 9. 网络接入建议

当前 `transport` 层只提供很薄的 TCP / WebSocket 服务器封装。

典型接法是：

1. 用 `transport` 或你自己的 HTTP/WebSocket/TCP 接入层收包
2. 做协议解码、鉴权和路由
3. 将在线连接包装成 `connection.Connection`
4. 调用 `Runtime` 的接入、移动、攻击、聊天等入口

也就是说，`nano` 提供 MMO 运行时，不强制规定你的网络协议格式。

## 10. 推荐的接入骨架

一个比较稳妥的业务工程骨架是：

- `cmd/server`：进程启动
- `internal/net`：协议编解码、连接适配、登录路由
- `internal/worldsetup`：世界、区域、场景模板初始化
- `internal/content`：怪物、掉落、技能定义和配置装载
- `internal/storage`：快照仓储、服务仓储实现
- `nano`：作为底层运行时框架

这样既保留了框架主路径清晰，也不会把你的业务侧代码塞回框架内部。

如果你已经跑通这一章，下一步建议直接看：

1. [`recipes.md`](./recipes.md)
2. [`persistence-and-recovery.md`](./persistence-and-recovery.md)
3. [`operations-and-debugging.md`](./operations-and-debugging.md)

## 11. 服务层与同步

跑通玩家进图和基础战斗后，下一步通常是把长期稳定状态接进服务层，而不是继续往 `Scene` 里堆逻辑。

第一批最常见的服务是：

- `Inventory`
- `Mail`
- `Stats`
- `Skills`
- `Buffs`
- `Economy`

分工只要记住三条：

- 高频仿真状态进 `Scene`
- 跨场景稳定状态进服务层
- 玩家上下文、动作入口和服务装配由 `Runtime` 串起来

同步面也保持同样原则：

- `MemoryConnection.Outbox()` 适合本地演示
- `Scene.Events()` 更适合内部观察，不是可靠消息队列
- 断线追平优先看 `RecentEventsAfter(...)`、`Snapshot()`、`EventWindowStatus()`

## 12. 快照、重连、副本与匹配

正式项目应尽早把快照路径接起来：

```go
r.SetPlayerSnapshotRepository(repo)
coordinator := nano.NewStagedPlayerSnapshotSaveCoordinator(stage1, stage2)
r.SetPlayerSnapshotSaveCoordinator(coordinator)
```

常用入口：

- `BuildPlayerSnapshot`
- `RestorePlayerSnapshot`
- `ReconnectPlayer`

目标不是“重登后重新造角色”，而是恢复原有上下文、场景状态和同步版本。

常驻地图跑通后，第二条主链路通常是副本：

1. 准备模板场景
2. 保证目标玩家已在线
3. `CreateInstance(...)` 或 `CreatePartyInstance(...)`
4. `StartInstanceEncounter(...)`

如果副本通过匹配进入，再补一层：

1. `QueueMatch(...)`
2. `MatchmakeWithConfirmation(...)`
3. `ConfirmMatchEntry(...)`

实例场景由运行时托管；常驻场景仍由业务自己启动。

## 13. 观测与推进顺序

观测不要放到最后，最少应接：

```go
a.SetLogger(logger)
a.SetAuditSink(auditSink)
metrics := a.Metrics()
diag := a.Diagnostics()
_ = metrics
_ = diag
```

优先观察：

- `PendingCommandCount`
- `StoredEventCount`
- `DroppedRealtimeEventCount`
- 心跳超时断线
- 重连次数

推荐推进顺序：

1. `App` 启停
2. 常驻 `World/Zone/Scene`
3. `ConnectPlayer`
4. `MovePlayer / AttackActor / CastSkill`
5. `Inventory / Mail / Stats / Skills`
6. `PlayerSnapshotRepository`
7. `ReconnectPlayer`
8. `CreateInstance / StartInstanceEncounter`
9. `QueueMatch / MatchmakeWithConfirmation`
10. `Logger / Metrics / Diagnostics / Audit`

## 14. 最后只看这个边界

- 进程或系统级装配：放 `App` / `Runtime`
- 场景内高频执行逻辑：放 `Scene` / `Driver`
- 跨场景稳定业务状态：放服务层
- 协议和监听细节：放 `transport` 或项目自己的接入层
