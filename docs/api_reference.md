# API 使用索引

本页不是把所有函数重新抄一遍，而是告诉你完成某项游戏任务应该从哪个公开入口开始。精确参数和返回值以代码中的中文 GoDoc 为准。

## 创建游戏内核

导入根包：

```go
import nano "github.com/QTTQ/nano-master"
```

| API | 用途 |
| --- | --- |
| `nano.LoadContent(data)` | 严格读取并校验 JSON 内容包 |
| `nano.NewGame(content, interval)` | 为内容地图创建权威引擎 |
| `GameEngine.Start(ctx)` | 启动全部地图 Tick |
| `GameEngine.Stop()` | 停止引擎持有的场景 |
| `GameEngine.EnterPlayer(mapID, playerID)` | 按出生点和默认技能加入玩家 |
| `GameEngine.ApplyInput(mapID, command)` | 提交 Godot 移动意图 |
| `GameEngine.ApplySkill(mapID, command)` | 提交内容技能意图 |
| `GameEngine.Snapshot(mapID, playerID)` | 获取玩家 AOI 权威快照 |

`EnterPlayer` 会拒绝空 ID、未知地图和重复玩家，不会通过重复进入覆盖原 Actor。

## 查询和校验内容

导入：

```go
import "github.com/QTTQ/nano-master/game"
```

| API | 用途 |
| --- | --- |
| `game.Load(data)` | 加载内容包 |
| `Content.Validate()` | 校验已有 Content 值 |
| `Content.Clone()` | 获取深拷贝 |
| `Content.Map(id)` | 查询地图副本 |
| `Content.Monster(id)` | 查询怪物副本 |
| `Content.Skill(id)` | 查询技能 |
| `Content.AI(id)` | 查询 AI |
| `Content.DropTable(id)` | 查询掉落表副本 |
| `Content.Instance(id)` | 查询副本定义副本 |
| `game.NewParty(...)` | 创建 2–8 人轻量队伍 |

## 权威世界

导入：

```go
import "github.com/QTTQ/nano-master/world"
```

### 世界与场景

| API | 用途 |
| --- | --- |
| `world.NewWorld()` | 创建世界根节点 |
| `world.NewZone(id)` | 创建区域 |
| `world.NewScene(id, interval)` | 创建固定 Tick 场景 |
| `world.NewSceneFromMapContent(map, interval)` | 从内容地图创建导航、阻挡和 AOI |
| `Scene.Start(ctx)` | 启动场景；上下文不能为空且同一 Scene 只能启动一次 |
| `Scene.Enter(entity)` | 加入实体；非法或重复 ID 返回 nil |
| `Scene.LeaveActor(id)` | 移除 Actor |
| `Scene.TransferActorTo(target, id)` | 保留运行状态地跨场景迁移 |

### 命令与战斗

| API | 用途 |
| --- | --- |
| `Scene.EnqueueSequencedMove(...)` | 提交带玩家序号的移动 |
| `Scene.EnqueueSequencedSkill(...)` | 提交带序号的权威技能 |
| `Scene.EnqueueAttack(...)` | 服务端内部提交攻击 |
| `Scene.ConfigureActorSkills(...)` | 配置技能、资源和冷却 |
| `Scene.SetCombatResolver(...)` | 替换战斗解析 |
| `Scene.SetDamageCalculator(...)` | 替换伤害公式 |

命令队列满会返回 `world.ErrCommandQueueFull`。网络读取协程不应阻塞等待场景队列。

### 扩展点（可选，不设置时行为不变）

| API | 用途 |
| --- | --- |
| `Scene.SetCommandObserver(observer)` | 订阅"某 Actor 的行动命令已被消费"，供回合制等外部状态机感知行动；`nil` 时不通知 |
| `Scene.Emit(event)` | 外部包发布自定义事件，走统一版本流，自动获得断线增量回放与快照纠偏 |

`CommandObserver.OnCommandConsumed` 在**释放场景锁之后**回调，观察者不会阻塞权威结算；`applied` 区分"行动成功"与"被拒绝"（目标不存在、冷却中、资源不足）。完整用法见 [回合制战斗接入](./turn_based.md)。

### 内容驱动组件

| API | 用途 |
| --- | --- |
| `world.NewMonsterFromContent(...)` | 从怪物模板创建实体 |
| `world.ConfigurePlayerSkillsFromContent(...)` | 配置玩家默认技能 |
| `world.ConfigureMonsterSkillsFromContent(...)` | 配置怪物技能 |
| `world.NewConfiguredAIDriverForMonster(...)` | 创建内容 AI |
| `world.NewConfiguredDropDriver(...)` | 从死亡事件解析内容掉落 |
| `world.NewInstanceManager(...)` | 创建队伍共享副本管理器 |

### 连接与玩家上下文

| API | 用途 |
| --- | --- |
| `connection.NewMemory(id)` | 创建测试用内存连接 |
| `connection.Connection` | 最小连接能力接口 |
| `player.NewContext(id)` | 创建玩家跨场景稳定上下文 |
| `Context.BindConnection(conn)` | 绑定活动连接 |
| `Context.ClearConnection(connID)` | 匹配 ID 时解除绑定 |
| `Context.SetLocation(zoneID, sceneID)` | 更新玩家当前位置 |

### 状态与同步

| API | 用途 |
| --- | --- |
| `Scene.Snapshot()` | 获取场景状态快照 |
| `Scene.SyncActors()` | 获取客户端同步实体 |
| `Scene.CanObserveActor(...)` | 判断 AOI 可见性 |
| `Scene.AcknowledgedSequence(playerID)` | 获取权威确认序号 |
| `Scene.RecentEventsAfter(...)` | 从事件窗口增量读取 |
| `Scene.SetCleanupInterval(d)` | 设置过期状态自动清理周期 |
| `Scene.CleanupStaleEntries()` | 手动触发过期状态清理 |

## Godot 协议

导入：

```go
import "github.com/QTTQ/nano-master/godot"
```

| API | 用途 |
| --- | --- |
| `godot.Encode(type, payload)` | 编码统一 JSON Envelope |
| `godot.Decode(data, expected, target)` | 校验类型并解码 |
| `godot.ApplyInput(scene, command)` | 把输入提交到权威世界 |
| `godot.ApplySkill(scene, content, command)` | 按内容解析并提交技能 |
| `godot.BuildStateSnapshot(...)` | 生成 Godot 快照 |
| `godot.MessageHeartbeat` / `HeartbeatCommand` | 应用层心跳和 RTT 协议 |
| `godot.NewPrediction(position)` | 创建预测辅助状态 |
| `Prediction.ApplyLocal(command)` | 应用本地预测输入 |
| `Prediction.Reconcile(snapshot)` | 使用权威快照纠偏 |
| `godot.InterpolatePosition(...)` | 计算渲染插值位置 |

客户端适配：

- Godot 4：[`sdk/godot/NanoClient.gd`](../sdk/godot/NanoClient.gd)
- Cocos Creator 3.x / 普通 Web：[`sdk/cocos/NanoClient.ts`](../sdk/cocos/NanoClient.ts)。它只依赖标准 `WebSocket`，不依赖 Cocos 场景 API。

## 回合制战斗

导入：

```go
import "github.com/QTTQ/nano-master/world/turn"
```

`world/turn` 以 `world.Driver` + `world.CommandObserver` 挂接在既有场景上，不修改场景循环，也不要求场景进入"回合模式"。

| API | 用途 |
| --- | --- |
| `turn.NewBattle(scene, config)` | 创建回合战斗；`config` 含参战方、回合上限、评级来源、敌方决策 |
| `Battle.Start()` | 开始战斗并进入第一个行动者的回合 |
| `Battle.SubmitRating(effectID)` | 提交当前行动者的评级（必须在行动之前） |
| `Battle.SubmitAction(command)` | 提交行动；未提交评级时返回 `ErrNoRatingSubmitted` |
| `Battle.SubmitEnemyAction(command)` | 手动模式下提交敌方行动 |
| `Battle.Abort()` | 中止战斗（玩家退出、场景销毁） |
| `Battle.Phase()/Round()/CurrentActorID()/Outcome()/Ended()` | 读取状态机快照 |
| `turn.ClientTrustedRating{}` | 直接采信客户端上报的评级（低风险场景默认） |
| `turn.RatingFunc(fn)` | 自定义评级来源（服务端复核、抽样审计） |
| `turn.EnemyPlanFunc(fn)` | 敌方回合决策；返回 `nil` 表示放弃行动 |

| 事件 | 触发时机 |
| --- | --- |
| `turn.TurnStartedEvent` | 进入某个行动者的回合 |
| `turn.TurnEndedEvent` | 该行动者的行动已结算 |
| `turn.BattleEndedEvent` | 战斗结束（胜利 / 失败 / 平局 / 中止） |

`RatingPending` 时行动命令不入队、战斗保持等待，不计失败也不耗回合。框架不内置伤害公式，`world.DamageCalculator` 由业务实现；完整说明与算例见 [回合制战斗接入](./turn_based.md)。

### 回合制协议

回合制消息与实时命令共用同一套 `godot.Envelope`，客户端不需要为回合制单独实现连接与重连。

| 消息 | 方向 | 载荷 | 适配入口 |
| --- | --- | --- | --- |
| `turn_rating` | 客户端 → 服务端 | `godot.TurnRatingCommand` | `godot.ApplyTurnRating(battle, command)` |
| `turn_action` | 客户端 → 服务端 | `godot.TurnActionCommand` | `godot.ApplyTurnAction(battle, command)` |
| `turn_state` | 服务端 → 客户端 | `godot.TurnState` | `godot.BuildTurnState(scene, battle, lastDamage)` |

适配错误：`ErrTurnBattleRequired`、`ErrTurnPlayerMismatch`（越权提交）、`ErrTurnTargetNotInBattle`（目标不在战斗中）。

客户端 SDK 方法见 [Cocos SDK](../sdk/cocos/README.md) 与 [Godot SDK](../sdk/godot/README.md)。

## 网络承载

导入：

```go
import "github.com/QTTQ/nano-master/transport"
```

| API | 用途 |
| --- | --- |
| `transport.NewManagedWebSocketHandler(...)` | 启用连接准入、消息限流、出站队列、慢连接剔除和写超时 |
| `transport.WebSocketConfig.Admission` | 在 WebSocket 升级前接入轻量票据、IP 黑名单或维护模式策略 |
| `transport.WebSocketConfig.OriginPatterns` | 明确允许的浏览器跨域来源；默认只允许同源 |
| `transport.WebSocketConfig.RateLimitKeyCapacity` | 限制 IP/账号限流桶数量，保护长期运行进程的内存 |
| `transport.NewMetricsCollector(...)` | 创建内存指标并可转接外部监控 |
| `transport.PrometheusHandler(metrics)` | 暴露 Prometheus 文本指标 |
| `transport.NewCircuitBreaker(...)` | 为新连接启用轻量断路器 |
| `transport.NewWSServer(addr, path, handler)` | 创建 WebSocket 服务 |
| `WSServer.Start/Stop` | 启停并回收活动连接 |
| `transport.NewTCPServer(addr, handler)` | 创建原始 TCP 服务 |
| `TCPServer.Start/Stop` | 启停 TCP 服务 |

## 可选长期服务

以下包不属于最小主路径，需要时单独导入：

- `inventory`、`equipment`、`warehouse`
- `mail`、`economy`、`loot`
- `chat`、`social`、`guild`
- `matchmaking`、`instances`
- `stats`、`skills`、`buffs`、`quests`、`achievements`
- `trade`、`auction`
- `app`、`runtime`

接法见 [可选服务与 Runtime](./optional_services.md)。
