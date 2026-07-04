# API 参考索引

这页不是 `godoc` 抄录，而是主路径 API 地图。

先记住默认优先级：

1. 业务项目优先接 `nano`
2. 项目装配优先接 `app.App`
3. 需要更细控制时接 `runtime.Runtime`
4. 只有做底层仿真和维护时才直接操作 `world`

## `nano`

适合业务方直接起项目。

常用构造器：

- `nano.New(cfg)`
- `nano.NewStaticAuthenticator(identities)`
- `nano.NewWorld()`
- `nano.NewZone(id)`
- `nano.NewScene(id, interval)`
- `nano.NewMemoryConnection(id)`

常用对象帮助器：

- `nano.NewMonster(id, x, y, maxHP)`
- `nano.NewSwarmGroup(cfg)`
  - 创建轻量怪群纯模型；适合在装配阶段先构好配置，再交给 `runtime` / `world.Scene` 注册到具体场景
- `nano.NewDefaultCombatResolver(calculator)`
- `nano.NewItemStack(itemID, quantity)`
- `nano.NewBoundItemStack(itemID, quantity)`
- `nano.NewMailMessage(subject, body)`

持久化与扩展帮助器：

- `nano.NewStagedPlayerSnapshotSaveCoordinator(stages...)`
- `nano.NewMemoryCompensationTaskStore()`
- `nano.NewShardedPlayerSnapshotRepository(...)`
- `nano.NewModuloPlayerSnapshotShardRouter(shardIDs...)`
- `nano.ResolveCombatFormulaBuckets(buckets)`
- `nano.BuildCombatFormulaSnapshot(kind, buckets)`

适用判断：

- 只想快速启动、装世界、接玩家、调服务：优先只用 `nano`

## `app.App`

适合项目启动和业务统一入口。

生命周期与访问：

- `Start(ctx)`
- `Stop(ctx)`
- `Done()`
- `Runtime()`

服务访问：

- `Inventory()` `Mail()` `Equipment()` `Warehouse()`
- `Broadcast()` `Chat()` `Social()` `Guild()`
- `Stats()` `Skills()` `Buffs()` `Quests()` `Achievements()`
- `Economy()` `Loot()` `Trade()` `Auction()`
- `GM()` `Matchmaking()`

常用高层包装：

- 邮件：`SendMail` `SendTemplateMail` `SendBatchMail`
- 装备：`EquipItem` `ReplaceEquipment`
- 组队：`CreateParty` `AddPartyMember` `TransferPartyLeadership` `KickPartyMember` `LeaveParty`
- 匹配：`QueueMatch` `QueuedMatch` `CancelMatch` `ExpireQueuedMatches`
- ready-check：`MatchmakeWithConfirmation` `ConfirmMatchEntry` `RejectMatchEntry`
- 副本：`StartInstanceEncounter` `AdvanceInstanceWave` `CompleteInstanceBoss` `CloseInstanceRoom`
- 公会：`CreateGuild` `AddGuildMember` `ApplyToGuild` `ApproveGuildApplication`

观测入口：

- `SetLogger`
- `SetAuditSink`
- `Metrics`
- `Diagnostics`

进阶调试：

- `BuildCombatStateSnapshot`
- `CombatStageView`
- `SceneCombatStageViews`
- `SceneCombatSummary`
- `ExportStateSyncWorldRisk`
- `CaptureStateSyncHealthTrend`

使用建议：

- 大多数业务代码直接依赖 `App`
- `app/app.go` 后半段一批长链分析接口偏维护面，不是普通接入主路径

## `runtime.Runtime`

适合系统装配、在线治理、跨服务协调。

生命周期与核心对象：

- `Start(ctx)` `Stop(ctx)` `Done()`
- `Gateway()` `World()`

连接与在线：

- `SetAuthenticator`
- `SetConflictPolicy`
- `SetHeartbeatConfig`
- `RecordHeartbeat`
- `IsPlayerOnline`
- `ConnectPlayer`
- `ConnectAuthenticatedPlayer`
- `DisconnectPlayer`
- `ReconnectPlayer`
- `ReconnectAuthenticatedPlayer`
- `Player`

场景与动作：

- `MovePlayer`
- `MovePlayerTo`
  - 依赖场景已挂载的格子导航图；路径会叠加当前活体占位，执行中若下一格被阻挡会按当前权威状态局部重算
- `TransferPlayer`
- `SceneSnapshot`
- `RegisterSceneSwarm`
  - 向指定场景注册一个 scene-owned 轻量怪群；适合把 `nano.NewSwarmGroup` 产物挂到运行时主路径
  - 这一步只负责把 swarm 权威状态注册进场景；默认不会自动开启索敌/攻击
- `InstallSceneSwarmCombatDriver`
  - 为指定场景显式安装轻量怪群战斗驱动；只有安装后，场景 Tick 才会推进 swarm 的索敌、入战、攻击冷却和自动攻击
  - 重复调用这个 runtime 安装入口是幂等的；当前设计刻意不走“所有场景默认启用”，避免误伤未准备好的旧场景
  - 如果业务已经手工执行过 `scene.AddDriver(world.NewSwarmCombatDriver())`，runtime 当前无法识别这个外部同类 driver；这种混用场景需要业务自己避免重复安装
- `DamageSceneSwarm`
  - 对指定场景中的怪群施加权威伤害；对外主入口推荐走这里，不要在业务层直接持有场景内部 swarm 状态
- `SceneSwarmSnapshot`
  - 返回指定怪群的稳定快照；缺失场景或怪群时返回显式错误，便于脚本区分定位失败和空状态
- `AttackActor` `AttackPlayer` `CastSkill` `InterruptSkillCast`
- `HealActor` `ApplyShield` `ApplyBarrier` `RevivePlayer`
- `SetScenePlayerCombatEnabled`
- `AddThreat` `ThreatSnapshot` `ClearThreat` `ResetSceneThreats` `HighestThreatTarget`
- `CombatRelation`
- `SetSceneInstanceResetPlayerPlacement` `SceneInstanceResetPlayerPlacement`
  - 用来控制 `ResetInstanceEncounter` 时玩家是保位、按场景出生点回位，还是统一回到指定坐标
  - 模板场景上的设置会在实例创建时自动继承到实例场景，适合副本营地、原地重开点和 Boss 重置回位

副本与匹配：

- `CreateInstance` `CreatePartyInstance` `TransferParty`
  - `CreateInstance` 创建实例时会继承模板场景的玩家出生点、静态导航图和已配置的副本重置回位策略，保证副本内的 `MoveTo`、回位和怪物寻路使用同一份环境定义
- `Matchmake` `QueueMatch` `QueuedMatch` `CancelMatch` `ExpireQueuedMatches`
- `MatchmakeWithConfirmation` `ConfirmMatchEntry` `RejectMatchEntry`
- `SetMatchmakingConfig`
- `SetMatchConfirmationRejectRequeue`
- `SetMatchConfirmationTimeoutRequeue`
- `SetMatchQueueGroup`
- `SetInstanceEncounterScript` `DeleteInstanceEncounterScript`
- `StartInstanceEncounter` `AdvanceInstanceWave`
- `FailInstanceEncounter` `ResetInstanceEncounter`
  - `ResetInstanceEncounter` 现在不仅重置流程、怪物和仇恨，也会按实例场景回位策略重置玩家站位、刷新后续复活使用的出生锚点，并统一清理旧的 `MoveTo` 任务与未完成施法
- `CompleteInstanceBoss` `CompleteInstanceBossWithResult` `CompleteInstanceBossWithCombatTags`
- `BroadcastInstanceResult`
- `CloseInstanceRoom` `CloseInstanceRoomWithResult` `AbortInstanceRoom`

服务访问：

- `Inventory` `Mail` `Equipment` `Warehouse`
- `Broadcast` `Chat` `Social` `Guild`
- `Stats` `Skills` `Buffs` `Quests` `Achievements`
- `Economy` `Loot` `Trade` `Auction`
- `GM` `Matchmaking` `Instances`
- 扩展辅助：`DispelBuffs` `ApplyPlayerMutation`

持久化与补偿：

- `SetPlayerSnapshotRepository` `PlayerSnapshotRepository`
- `SetPlayerSnapshotSaveCoordinator` `PlayerSnapshotSaveCoordinator`
- `BuildPlayerSnapshot` `RestorePlayerSnapshot`
- `EnableAsyncPlayerSnapshotSaves`
- `SetCompensationTaskStore` `CompensationTaskStore`
- `ReplayPendingCompensationTasks` `QueryCompensationTasks`

战斗公式、复活、同步：

- 公式：`SetCombatFormulaModifiers` `CombatFormulaModifiers` `SetCombatFormulaProfiles` `CombatFormulaProfiles`
- 场景/上下文公式：`SetSceneCombatFormulaProfile` `SceneCombatFormulaProfile` `SetCombatFormulaContextProfile` `CombatFormulaContextProfile` `SetSceneCombatFormulaContext` `SceneCombatFormulaContext`
- 复活：`SetReviveProtectionDuration` `ReviveProtectionDuration` `ReviveProtectionUntil`
- 复活冷却：`SetReviveCooldownDuration` `ReviveCooldownDuration` `ReviveCooldownUntil`
- 安全复活锁：`SetSafeReviveActionLockDuration` `SafeReviveActionLockDuration` `SafeReviveActionLockedUntil`
- 复活落点：`SetPlayerReviveDestination` `PlayerReviveDestination` `SetSceneReviveDestination` `SceneReviveDestination`
- 状态同步：`ConfirmStateSync` `ConfirmStateSyncWithOptions` `ForceStateSyncCorrection` `ForceStateSyncCorrectionDetailed`
- 观察者差量同步配置：`SetSceneSyncConfig` `SceneSyncConfig`
  - `SceneSyncConfig` 用来统一调整 `delta_frame` 收敛器的兴趣层半径与压力阈值；业务如果要适配 MMO、MOBA 或 Godot 客户端不同同步节奏，优先走这里，不要散落在网关或场景脚本里各自判断
  - 当前帧协议会在 `ObserverSyncFrame.Hints.Pressure` 暴露运行时压力等级，在 `ObserverObjectView.Layer` 暴露 `core/near/far` 兴趣层；`swarm` 则只同步群体摘要，不展开每个单位位置
- 同步诊断：`StateSyncCursor` `LastStateSyncDecision` `StateSyncDecisionHistory` `StateSyncDecisionHealth`
- 世界健康：`StateSyncSceneHealth` `StateSyncZoneHealth` `StateSyncWorldHealth` `StateSyncHealthHotspots`
- 导出：`ExportStateSyncHealthSnapshot` `ExportStateSyncWorldRisk` `CaptureStateSyncHealthTrend`

掉落与归档：

- 场景掉落：`SetSceneLootRecoveryHandler` `SceneLootRecoveryHandler` `UseMailSceneLootRecovery` `SpawnSceneLoot` `SpawnInstanceSceneLoot` `PickupSceneLoot` `CollectExpiredSceneLoot`
- 归档：`SetTradeArchiveRepository` `LoadTradeArchive` `QueryTradeArchives` `SummarizeTradeArchives`
- 关闭结果：`SetClosedAuctionListingRepository` `LoadClosedAuctionListing` `QueryClosedAuctionListings` `SummarizeClosedAuctionListings` `SummarizeClosedResultDashboard` `QueryClosedResultDashboardPreset`

使用建议：

- 跨服务、跨场景、生命周期相关能力优先进 `Runtime`
- 副本、重连、快照、同步诊断的主控制面都在这里

## `world.Scene`

适合高频仿真。

生命周期与配置：

- `Start(ctx)`
- `AddDriver(driver)`
- `SetAOIRadius` `AOIRadius`
- `SetNavigationGrid` `NavigationGrid` `NavigationGridWithOccupancy`
  - `NavigationGridWithOccupancy` 会在静态导航图上叠加当前活体 Actor 占位，适合服务端寻路、怪物 AI 和动态阻挡校验
- `SetPlayerCombatEnabled` `PlayerCombatEnabled`
- `SetEventWindowSize`
- `SetCombatResolver`
- `SetDamageCalculator`

实体与迁移：

- `Enter`
- `EnterPlayer`
- `EnterTransferredPlayer`
- `LeavePlayer`
- `LeaveActor`

命令：

- `EnqueueCommand`
- `EnqueueAttack`
- `EnqueueHeal`
- `EnqueueShield`
- `EnqueueRevive`

事件、快照、诊断：

- `Events()`
- `SyncVersion()`
- `RecentEventsAfter(version, limit)`
  - `SwarmBehaviorUpdatedEvent` 会通过这条统一版本流对外可见；适合客户端或观测脚本跟踪 swarm 的锁定目标、入战状态和攻击冷却推进
- `EventWindowStatus()`
- `Snapshot()`
  - 返回 `SceneSnapshot`；除 `Actors` 外，`SceneSnapshot.Swarms` 也会携带当前场景内全部轻量怪群的稳定快照，适合统一同步和观测
  - `SceneSnapshot.Swarms[i].BehaviorState` 是 swarm 行为层的当前最小权威态；典型关注项是 `CurrentTargetID`、`InCombat`、`NextAttackTick` 和 `AttackReady`
- `PendingCommandCount()`
- `TickCount()`
- `PlayerCount()` `ActorCount()`

查询与仇恨：

- `Actor`
- `FindNearestActor`
- `FindHighestThreatActor`
- `AddThreat`
- `ClearThreat`
- `ClearAllThreats`
- `ThreatSnapshot`

施法与效果：

- `EmitCastStarted`
- `EmitCastInterrupted`
- `EmitCastCompleted`
- `ApplyEffectDamage`
- `ApplyEffectHealing`
- `ApplySwarmDamage`
  - scene 内部的权威驱动面；适合运行时和底层仿真转发调用，对外业务入口仍优先走 `runtime` / `nano`

轻量怪群推荐接入顺序：

1. 用 `nano.NewSwarmGroup(cfg)` 或 `swarm.NewGroup(cfg)` 创建纯模型
2. 调 `runtime.RegisterSceneSwarm(zoneID, sceneID, group)` 挂到目标场景
3. 需要 swarm 自动战斗的场景，再显式调 `runtime.InstallSceneSwarmCombatDriver(zoneID, sceneID)`
   - 如果你已经手工往 `world.Scene` 里加过 `world.NewSwarmCombatDriver()`，不要再重复走 runtime 安装入口
4. 通过 `runtime.SceneSnapshot(...)` 读取 `SceneSnapshot.Swarms`，或通过场景事件流 / `state_sync` 观察 `SwarmBehaviorUpdatedEvent`

使用建议：

- 普通接入尽量经由 `Runtime`
- 事件窗口用于追平，`Events()` 不是可靠消息队列

## `world.World` / `world.Zone`

只负责组织空间结构。

`world.World`：

- `AddZone(zone)`
- `Zone(id)`
- `Scene(zoneID, sceneID)`
- `Zones()`

`world.Zone`：

- `ID()`
- `AddScene(scene)`
- `RemoveScene(id)`
- `Scene(id)`
- `Scenes()`

## `connection` / `transport`

`connection.Connection` 最小契约：

- `ID()`
- `Send([]byte)`
- `Close()`

`connection.Memory`：

- `NewMemory(id)`
- `Closed()`
- `Outbox()`

`transport.Server`：

- `Start(ctx)`
- `Stop(ctx)`

`transport.WSServer`：

- `NewWSServer(addr, path, handler)`
- `Handler()`
- `Start(ctx)` `Stop(ctx)`
- `ListenAndServe()` `ListenAndServeTLS(certificate, key)`

`transport.TCPServer`：

- `NewTCPServer(addr, handler)`
- `Start(ctx)` `Stop(ctx)`

## 接入方先记住这些入口

1. `nano.New`
2. `nano.NewWorld / NewZone / NewScene`
3. `app.Start / Stop`
4. `runtime.ConnectPlayer / ReconnectPlayer / DisconnectPlayer`
5. `runtime.MovePlayer / TransferPlayer`
6. `runtime.AttackActor / CastSkill / HealActor / RevivePlayer`
7. `runtime.QueueMatch / MatchmakeWithConfirmation / StartInstanceEncounter`
8. `runtime.BuildPlayerSnapshot / RestorePlayerSnapshot`
9. `runtime.Diagnostics / Metrics / ExportStateSyncWorldRisk`

## 维护者先记住这些入口

1. `runtime.Start / Stop`
2. `runtime.SetAuthenticator / SetConflictPolicy / SetHeartbeatConfig`
3. `runtime.SetCombatFormulaProfiles / SetCombatFormulaModifiers`
4. `runtime.SetPlayerSnapshotRepository / SetPlayerSnapshotSaveCoordinator`
5. `runtime.EnableAsyncPlayerSnapshotSaves / ReplayPendingCompensationTasks`
6. `world.Scene.Start / AddDriver / Events / RecentEventsAfter / EventWindowStatus`
7. `runtime.ExportStateSyncHealthSnapshot / StateSyncHealthHotspots`
8. `runtime.SetInstanceEncounterScript / CloseInstanceRoomWithResult`

## 最后一个判断

- 给业务方的简洁入口：优先 `nano` 或 `app`
- 系统装配、生命周期、跨服务协同：优先 `runtime`
- 场景内高频状态或仿真：优先 `world.Scene`
- 协议和监听细节：优先 `connection` / `transport`
