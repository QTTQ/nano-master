# 常见接入配方与清单

这份文档给的是两类最实用的落地材料：

- “拿来就能套”的接法
- “按阶段推进”的接入清单

## 配方 1：最小本地战斗场景

适用：本地演示、自动化测试基线、新项目第一条跑通链路。

1. `nano.New(nano.Config{})`
2. `Start(ctx)`
3. 创建并启动 `Scene`
4. 接入一个 `MemoryConnection`
5. `ConnectPlayer(...)`
6. `scene.Enter(nano.NewMonster(...))`
7. `MovePlayer(...)`
8. `AttackActor(...)`
9. 查看 `conn.Outbox()`

参考：

- [docs/get_started.md](../get_started.md)
- [examples/demo/mmo/main.go](../../examples/demo/mmo/main.go)

## 配方 2：真实登录接入

适用：你已经有账号系统或令牌系统。

1. 在接入层完成协议解析
2. 对登录凭证做校验
3. 实现 `auth.Authenticator`
4. 登录成功后调用 `ConnectAuthenticatedPlayer(...)`
5. 重连时调用 `ReconnectAuthenticatedPlayer(...)`

- 登录服负责发令牌
- 游戏服负责消费令牌并进入运行时
- 不要把鉴权逻辑写死在 `Scene` 或普通服务层里

## 配方 3：用副本模板创建实例

适用：副本、战场、房间式玩法。

1. 创建模板场景 `templateScene`
2. 把模板场景放入某个 `Zone`
3. 保证玩家当前已经在线
4. 调用 `CreateInstance(zoneID, templateSceneID, playerIDs)`
5. 或用 `CreatePartyInstance(...)`

- 运行时创建独立实例场景
- 复制模板结构
- 托管实例场景生命周期
- 自动迁入玩家

模板里优先放：

- Tick 间隔
- 场景级开关
- 模板怪物布局
- 副本驱动基础配置

## 配方 4：接角色快照落盘

适用：支持断线恢复和停服恢复。

1. 实现 `PlayerSnapshotRepository`
2. 需要版本控制时实现 `VersionedPlayerSnapshotRepository`
3. 调用 `SetPlayerSnapshotRepository(repo)`
4. 验证断线、停服、重连三条路径

如果还要顺带保存：

- 外部索引
- 任务日志
- 缓存写入

5. 使用 `NewStagedPlayerSnapshotSaveCoordinator(...)`
6. 调用 `SetPlayerSnapshotSaveCoordinator(...)`

## 配方 5：给场景接怪物 AI

适用：刷怪、巡逻、简单追击。

1. 实现 `Driver`
2. 在 `Tick(scene)` 中查怪物与目标
3. 用 `scene.EnqueueCommand(...)` 发移动命令
4. 需要时调用 `scene.ApplyEffectDamage(...)` 或 `scene.AddThreat(...)`

- Tick 内逻辑保持短小
- 不要在 `Driver` 内做慢 I/O
- 复杂脚本编排在业务层或副本流程层继续装配

## 配方 6：接入日志、指标和排障

适用：本地调试、联调、线上观测。

1. `SetLogger(...)`
2. `SetAuditSink(...)`
3. 定时抓取 `Metrics().Snapshot()`
4. 定时抓取 `Diagnostics()`

重点看：

- `PendingCommandCount`
- `StoredEventCount`
- `DroppedRealtimeEventCount`

异常判断：

- `PendingCommandCount` 高：说明命令积压
- `DroppedRealtimeEventCount` 高：说明事件消费者跟不上

## 配方 7：匹配后进入 ready-check

适用：需要“匹配成功但不立刻迁图”的玩法。

1. 玩家调用 `QueueMatch(...)`
2. 服务端调用 `MatchmakeWithConfirmation(...)`
3. 给玩家下发 ready-check 或入场确认提示
4. 玩家确认后继续推进实例激活

常见场景：

- 排本
- 战场
- 组队副本

## 配方 8：在线热修排障顺序

如果你线上遇到“玩家说状态不对”，建议按这个顺序查：

1. `Diagnostics()` 看场景是否积压
2. 看 `DroppedRealtimeEventCount`
3. 看玩家是否刚经历重连或纠偏
4. 看审计和日志里是否有连接冲突、断线、状态纠偏
5. 再看战斗摘要或相关服务状态

不要第一时间就怀疑“网络不稳”。
当前框架已经能把很多问题缩小到：

- 连接问题
- 场景积压
- 事件降级
- 重连恢复
- 业务逻辑本身

## 项目接入清单

这份清单面向“准备把 `nano` 正式接进一个 MMO 项目”的团队。

目标不是解释概念，而是帮助你按顺序完成最小可运行、可恢复、可观测的接入。

### 阶段 1：跑通最小世界

检查项：

- [ ] 创建 `app.App`
- [ ] 调用 `Start(ctx)` / `Stop(ctx)`
- [ ] 创建至少一个 `Scene`
- [ ] 将 `Scene` 放入 `Zone`
- [ ] 将 `Zone` 注册到 `Runtime.World()`
- [ ] 使用 `ConnectPlayer(...)` 让一个测试玩家进入场景
- [ ] 调用 `MovePlayer(...)`，确认连接可以收到输出事件

通过标准：

- 服务能启动并优雅停止
- 玩家能进入场景
- 玩家移动会产生 `state_sync` 输出
- `Runtime.Diagnostics()` 能看到场景和玩家

### 阶段 2：接真实网络边界

检查项：

- [ ] 确定接入层协议格式
- [ ] 把真实连接包装成 `connection.Connection`
- [ ] 登录成功后调用 `ConnectPlayer(...)` 或 `ConnectAuthenticatedPlayer(...)`
- [ ] 业务心跳或 ping/pong 到达时调用 `RecordHeartbeat(...)`
- [ ] 断线时调用 `DisconnectPlayer(...)` 或让心跳超时接管

通过标准：

- 玩家可以通过真实网络接入
- 多次登录同一玩家时，冲突策略行为符合预期
- 心跳超时能把失活连接清掉
- `ConnectionCount`、在线人数和日志数据正确

### 阶段 3：接角色聚合状态

检查项：

- [ ] 确定角色最小聚合：位置、血量、货币、背包、属性、技能等
- [ ] 使用 `Stats`、`Inventory`、`Skills`、`Buffs` 等服务承接这些状态
- [ ] 定义至少一条“创建角色 / 初始化角色”的业务流程
- [ ] 为基础面板、背包和技能学习写最小初始化逻辑

通过标准：

- 新角色进入世界时状态完整
- 角色状态在同一运行时内跨场景稳定
- 战斗或奖励流程不需要把状态分散写到多个临时 map

### 阶段 4：接玩家快照与恢复

检查项：

- [ ] 实现或接入 `PlayerSnapshotRepository`
- [ ] 调用 `SetPlayerSnapshotRepository(...)`
- [ ] 需要时实现 `VersionedPlayerSnapshotRepository`
- [ ] 需要多阶段落盘时调用 `SetPlayerSnapshotSaveCoordinator(...)`
- [ ] 验证断线保存、停服保存、重连恢复

通过标准：

- 玩家断线后能恢复到正确场景和基础状态
- 重连不会重复创建 `SceneActor`
- 停服后重新启动能恢复到预期状态

### 阶段 5：接玩法基础闭环

检查项：

- [ ] 用 `Driver` 接入至少一种怪物或环境逻辑
- [ ] 通过 `AttackActor(...)` / `CastSkill(...)` 跑通基础战斗
- [ ] 用 `CombatResolver` 或 `DamageCalculator` 接入角色公式
- [ ] 用 `Loot` / `Economy` / `Inventory` 跑通一次奖励发放

通过标准：

- 角色能打怪、怪能追人
- 至少一条伤害路径跑通
- 奖励能进入背包或货币系统
- 事件和快照表现一致，没有明显状态漂移

### 阶段 6：接多人玩法外壳

可选能力：

- [ ] `Chat`
- [ ] `Social`
- [ ] `Guild`
- [ ] `Matchmaking`
- [ ] `Instances`
- [ ] `Trade`
- [ ] `Auction`

推荐顺序：

1. 聊天
2. 队伍 / 关系
3. 匹配
4. 实例 / 副本
5. 交易 / 拍卖

通过标准：

- 队伍状态与场景迁移不冲突
- 匹配后能创建实例并迁图
- 副本关闭、结果广播和回退流程可跑通

### 阶段 7：接观测与运维

检查项：

- [ ] 接 `SetLogger(...)`
- [ ] 接 `SetAuditSink(...)`
- [ ] 周期抓取 `Metrics().Snapshot()`
- [ ] 周期抓取 `Diagnostics()`
- [ ] 建立 GM 指令权限与审计规则

重点字段：

- `PendingCommandCount`
- `StoredEventCount`
- `DroppedRealtimeEventCount`
- 心跳超时断线计数
- 重连计数
- 状态纠偏计数

通过标准：

- 线上热点场景可快速定位
- 慢消费者降级可见
- 关键玩家操作可审计

### 阶段 8：上线前最低检查

- [ ] `go test ./...`
- [ ] `go test -race ./...`
- [ ] `go vet ./...`
- [ ] 跑一条真实登录 -> 移动 -> 战斗 -> 掉落 -> 断线 -> 重连链路
- [ ] 跑一条匹配 -> 创建实例 -> 副本结束 -> 回退链路
- [ ] 验证停服保存和重启恢复
- [ ] 检查日志、指标、诊断是否都有输出

### 常见错误

- 只启动 `Runtime`，没启动普通 `Scene`
- 场景已创建，但没注册到 `World`
- 玩家接入到了不存在的 `Zone/Scene`
- 把高频战斗状态放进慢服务，导致逻辑分裂
- 没有接快照仓储，却默认认为断线恢复会自动完整工作
- 接了 `Events()` 消费方，但不观察慢消费者降级计数

### 推荐最小上线组合

如果你不想一开始就铺太大，推荐最小上线组合：

- `World/Zone/Scene`
- `ConnectPlayer / ReconnectPlayer`
- `Stats`
- `Inventory`
- `Mail`
- `Economy`
- `Loot`
- `PlayerSnapshotRepository`
- `SetLogger / Metrics / Diagnostics`

这套已经足够支撑一个基础 PVE 在线世界雏形。
