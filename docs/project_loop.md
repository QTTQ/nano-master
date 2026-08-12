# Godot 多人游戏引擎主循环

> 本文件是 Nano 维护者的内部里程碑记录，不是游戏开发者使用手册。使用框架请从 [docs/README.md](./README.md) 开始。

本项目定位为：Godot 负责客户端表现，Go 负责服务器权威模拟的轻量多人游戏引擎框架。

固定主路径：

`nano → game → world → godot → transport`

## 默认循环

每个里程碑自动按以下步骤推进，不等待额外提醒：

1. 明确完整能力与验收条件。
2. 先补失败测试。
3. 实现最小清晰代码。
4. 运行 `go test ./...`。
5. 运行 `go test -race ./...`。
6. 运行 `go vet ./...`。
7. 记录缺口并自动进入下一里程碑。

## 里程碑状态

### M1 框架瘦身与主路径骨架：完成

- `nano.go` 从 956 行收口到约 100 行。
- `App` 从 188 个转发方法收口为生命周期和 `Runtime()`。
- 删除约 19,500 行关闭结果趋势、轮询和标签治理报表代码与重复测试。
- 建立 `game` 和 `godot` 包。
- 保留交易/拍卖归档和失败补偿所需的最小接口。

### M2 内容驱动的游戏规则：完成

- JSON 加载和启动校验。
- 地图尺寸、AOI、阻挡格和出生点。
- 怪物、技能、AI、掉落表和副本波次。
- 重复 ID、非法数值和跨内容引用校验。

### M3 权威世界游戏循环：完成

- 固定 Tick 场景和命令队列。
- 内容地图创建导航与出生环境。
- 内容怪物实例化和唯一运行时 ID。
- 客户端输入只入队，由碰撞和导航执行最终裁定。

### M4 战斗、AI 与掉落闭环：完成

- 技能伤害只从服务端内容包读取。
- 配置 AI 按范围索敌并在 Tick 中发起攻击。
- 怪物死亡事件解析配置掉落。
- Godot 快照同步生命、死亡、掉落和背包结果。

### M5 小型多人玩法：完成

- AOI 快照过滤。
- 2–8 人轻量队伍。
- 配置副本、重复模板实例、波次推进和完成状态。
- WebSocket 断线后恢复场景和背包状态。

### M6 Godot 协议与参考客户端：完成

- JSON Envelope。
- 登录、输入、技能、拾取、队伍和副本命令。
- 权威快照、确认序号和场景实体列表。
- 本地预测、未确认输入重放、纠偏和插值。
- RFC WebSocket 承载和端到端竞态测试。

### M7 完整 Godot 验收 Demo：完成

- 登录、大地图移动、打怪、掉落、拾取和背包。
- 组队、副本进入、波次状态和断线重连。
- 外部 JSON 内容包。
- 副本完成后返回大地图。
- 从零替换地图、怪物、技能和副本的教程。
- `gdlint` 静态检查通过。
- Godot 4.7.1 无窗口加载编辑器和实际启动主场景通过。

验收命令：

```bash
gdlint examples/demo/godot/main.gd
godot --headless --path examples/demo/godot -- --test-drop-reconcile
godot --headless --path examples/demo/godot --quit-after 5
```

### M8 可靠会话与权威同步：完成

- 玩家输入序号由权威 Tick 确认，重复和倒序命令不会重复执行。
- 同一玩家只有一个活跃连接，重连期间旧连接不能继续修改状态。
- 客户端空闲时仍持续收到 AOI 快照。
- 断线时的未确认移动在重连后正确恢复，不产生永久幽灵预测。
- 场景命令队列满时返回背压错误，不阻塞 Tick 消费锁。
- 旧事件确认入口固定使用事件窗口语义，不再受后台观察者帧生成时序影响。

### M9 完整权威技能规则：完成

- 技能所有权、射程、目标类型、冷却和资源消耗。
- 技能意图只在权威 Tick 中裁定，失败命令仍推进确认序号。
- 玩家和 AI 共用同一套技能规则。
- Godot 快照同步当前技能资源。

### M10 真正的队伍副本：完成

- 队伍共享副本、容量限制、成员迁移和离线恢复。
- 不同队伍使用不同运行场景，重复加入幂等。
- 最后一名成员返回后回收实例记录并停止场景。
- 双 WebSocket 玩家共同副本和 AOI 可见性测试通过。

### M11 简洁引擎入口收口：完成

- `nano` 直接装配内容、世界、Godot 协议和可选网络。
- 旧通用服务完全退出默认入口。
- `nano.NewGame` 提供地图装配、玩家进入、生命周期、输入、技能和快照入口。
- 根包依赖仅保留 `game`、`world`、`godot` 与标准库。
- 旧 MMO/Web Demo 改为显式导入 `app/runtime` 和可选服务。

### M12 多客户端端到端验收：完成

- 多 Godot 客户端覆盖 AOI、组队、副本、在途重连和断线恢复。
- Godot 支持通过 `--player-id` 启动多个独立玩家进程。
- 两个真实 Godot 4.7.1 客户端同时连接后均通过 AOI 快照发现对方。
- 修复 Go 空切片编码为 JSON `null` 时的 GDScript 集合类型错误。

### M13 权威掉落与怪物模板身份：完成

- 死亡事件驱动一次性掉落，禁止攻击尸体重复刷取。
- 副本运行 ID 与内容模板 ID 分离，按真实怪物模板解析掉落。
- 死亡事件携带模板 ID 和死亡位置，Demo 使用唯一掉落 ID。
- 掉落驱动从注册版本开始消费，不向后来登录的玩家补发历史死亡掉落。

### M14 跨场景玩家战斗状态：完成

- 迁移生命、资源、技能冷却与存活状态，并使用目标地图合法出生格。
- 迁移失败自动恢复源场景状态，并保留权威命令确认序号。

### M15 权威移动与命令背压：完成

- 无导航地图仍执行单步限制，全部入队 API 明确返回背压错误。
- 兼容 Runtime 入口把方向量归一为单格正交移动，AI 驱动明确采用本 Tick 放弃策略。

### M16 网络生命周期：完成

- WebSocket 活动连接回收与可重启服务；TCP handler 返回后关闭连接。
- Stop 等待网络处理协程退出，并支持上下文超时。
- 手动停止释放启动周期监听协程，超时停止保持关闭态直到处理器真正退出。

### M17 Godot 掉落权威纠偏：完成

- 快照驱动掉落新增、更新和删除，取消未确认的乐观删除。
- 增加真实 Godot 无网络掉落纠偏自测，覆盖幽灵节点、位置更新和拾取确认。

### M18 严格且不可变的内容包：完成

- 拒绝未知 JSON 字段，深拷贝内容切片，保护启动校验结果。
- Engine、InstanceManager、InstanceRun、掉落驱动和内容查询均不暴露共享嵌套切片。

### M19 可选 App 并发生命周期：完成

- 零值 App 并发 Runtime、Start、Stop、Done 无竞态。
- App 串行化 Runtime 创建和启停，避免并发重置底层生命周期原语。

## M13–M19 最终验收

- `go test ./...` 通过。
- `go test -race ./...` 通过。
- `go vet ./...` 通过。
- `gdlint examples/demo/godot/main.gd` 通过。
- Godot 4.7 掉落纠偏自测和主场景无窗口运行通过。
- 两个真实 Godot 客户端同时连接后，双方均通过 AOI 快照发现对方。

### M20 文档与构建入口收口：完成

- 删除 26 份已完成且引用旧结构的历史实施草稿。
- 正式文档围绕 `nano → game → world → godot → transport` 重写。
- `app/runtime` 和独立服务包收口为单独的可选扩展文档。
- 修复过期 Go 版本、旧根 API、旧分支名称和不存在的 cluster proto 构建入口。
- Makefile 提供当前可执行的 test、race、vet、check 和 Godot 验收目标。

### M21 中文公开 API 注释守卫：完成

- 新增 Go AST 测试，扫描全部生产 Go 文件中的导出类型、值、函数和方法。
- 中文职责注释缺口从 64 个收口到 0。
- 私有蓝图存储和同步收集器不再暴露无意义的大写方法。
- 示例连接、Driver、Picker 和 Runtime 仓储适配器的接口实现均有中文说明。

### M22 静态无用代码与依赖整理：完成

- 删除 2 个没有调用方的私有 Runtime 方法，保留对外 API 和驱动入口。
- staticcheck 告警从 23 个收口到 0，切片复制继续保留独立底层数组。
- `websocket` 恢复为直接依赖，`go mod tidy -diff` 无差异。
- 修复副本重置与导航 Tick 交错时，旧 MoveTo 快照可能重新插回任务表的逻辑竞态。
- 每次自动寻路使用独立任务代次，取消、切图和重置后的旧 Tick 不能复活或误删新任务。

### M23 主路径模块复审：完成

- 按 `nano → game → world → godot → transport` 复核公开文档、输入校验、生命周期、并发与同步边界。
- `Scene` 对 nil 实体、空 ID、重复 Actor、nil Driver、nil Scene 和 nil 启动上下文均采用明确拒绝或忽略语义，不再 panic 或覆盖权威状态。
- `GameEngine.EnterPlayer` 拒绝同地图重复进入，避免借重复登录重置 Actor。
- 重新核对死亡事件掉落、跨场景状态迁移、怪物模板身份、网络连接回收、无导航单步限制和 Godot 掉落删除，当前实现与测试一致。
- 未对只有风格争议、无法复现或没有用户影响的线索做额外改造。

### M24 可选 Runtime 与服务复审：完成

- 根包依赖扫描确认 `app/runtime`、存储和独立服务没有重新进入 nano 主入口。
- 修复成就、Buff、经济、邮件信箱、任务、技能、社交和属性服务的仓储首次读取失败缓存污染。
- 服务现在只在读取成功后标记已加载；临时失败后的下一次调用会重新读取真实存档。
- 背包版本仓储和邮件模板原本已在成功后标记加载，保持不变。
- 全量 test、race、vet、staticcheck、依赖整理和中文 API 注释守卫通过。

## M20–M24 最终验收

- `go test ./...`、`go test -race ./...`、`go vet ./...` 通过。
- staticcheck 无告警，`go mod tidy -diff` 无输出，中文公开 API 注释守卫通过。
- `gdlint examples/demo/godot/main.gd` 通过。
- Godot 4.7 掉落权威纠偏自测输出 `DROP_RECONCILE_OK`，主场景无窗口启动通过。
- 两个真实 Godot 客户端分别输出 `MULTIPLAYER_READY:hero-a:hero-b` 与 `MULTIPLAYER_READY:hero-b:hero-a`。

### M25 面向游戏开发者的文档重构：完成

- 删除已完成的 `docs/superpowers` 内部计划和含义不清的 `docs/manual` 目录。
- `docs/README.md` 按“运行 Demo、接 Godot、开发游戏、查 API、加服务、改框架”提供明确入口。
- 快速开始给出完整启动命令、双客户端运行方式和可复制的最小 Go 项目。
- Godot 文档覆盖 Envelope、全部客户端命令、快照、预测、纠偏、AOI 删除语义和断线重连。
- 游戏开发文档覆盖内容包、地图、怪物、AI、战斗、掉落、队伍、副本、Driver 和状态放置原则。

### M26 传输治理与双客户端 SDK：完成

- 增加 WebSocket 最大连接数、单 IP 连接数、连接/来源/账号消息限流。
- 增加每连接有界出站队列、慢连接剔除、写超时和可选连接断路器。
- 增加服务端空闲连接超时，配合客户端应用层心跳清理半开连接。
- 增加网络读写延迟、收发字节、错误、队列丢弃和活动连接指标，并提供 Prometheus 文本导出与外部指标接收器。
- Godot Demo 切换到托管 WebSocket 会话，并补应用层心跳确认。
- 提供可复制的 Godot 4 GDScript SDK 和 Cocos Creator TypeScript SDK，覆盖连接、重连、心跳、输入、快照、预测纠偏和插值。
- 明确 Godot Demo、Godot SDK、Cocos/Web TypeScript SDK 与 HTTP/SSE Web MMO Demo 的边界，避免把示例和必需依赖混为一谈。
- 删除旧的裸 WebSocket handler 和 `Write` 兼容别名，当前开发阶段只保留托管 `Read/Send/Close` API。
- 增加升级前 `Admission` 准入回调；修复断路器半开探测连接未结束时可能永久卡住的问题。
- 修复 Godot 连接替换时的旧连接回收，以及 Cocos 迟到心跳确认误触发超时的问题。
- 限制 IP/账号限流桶数量并淘汰最久未使用 key，避免伪造 key 造成长期内存增长。
- 统一识别包装后的 `net.ErrClosed`，避免 TCP/WebSocket 重复停止在并发关闭时偶发返回网络错误。

### M26 验收

- `go test ./...` 通过。
- `go test -race ./...` 通过。
- `go vet ./...` 通过。
- `staticcheck ./...` 通过。
- Cocos SDK 通过 TypeScript strict 编译检查。
- Markdown 本地链接检查通过。
- Godot 运行时未安装在当前验收环境；SDK 文件已按 Godot 4 语法编写，完整 Godot headless 验收需在安装 Godot 4 的开发机执行。

### M27 事件分发重构与连接/玩家测试覆盖：完成

- 移除 `eventDispatchMu` 和 `pendingEvents` 暂存层，`emitEventLocked` 直接向事件通道发送。
- 删除 `flushPendingEventsAfterUnlockLocked` 脆弱锁模式，消除 unlock-then-lock 契约风险。
- 关闭路径简化，不再依赖额外的 `eventDispatchMu` 保护。
- 新增 `CleanupStaleEntries` 和 `SetCleanupInterval` 清理过期 `swarmRevisions` 和 `threatTables` 条目，避免长期运行后 map 无界增长。
- `connection` 包新增 9 个测试用例，覆盖创建、Send/Outbox、关闭后行为、隔离性和并发安全。
- `player` 包新增 13 个测试用例，覆盖连接绑定、清除、位置更新和并发安全。
- `go test ./...`、`go test -race ./...`、`go vet ./...` 全部通过。

### M27 验收

- `go test ./...` 通过。
- `go test -race ./...` 通过。
- `go vet ./...` 通过。

## 非目标
