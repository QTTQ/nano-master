# Web MMO Demo 设计说明

## 目标

基于当前仓库已有的 Go MMO 运行时，提供一个可直接启动、可直接游玩的浏览器 Demo。这个 Demo 不引入额外前端构建链路，直接由 Go 进程同时承载运行时、HTTP 接口、SSE 推送和静态页面，用最短路径展示框架的核心能力。

这轮目标不是继续堆零散按钮，而是把 Demo 收口成一个“单人可玩的副本小游戏”：

- 玩家先在野外热身，学习移动、选怪、普攻和技能攻击
- 进入副本后有明确目标、波次推进、Boss 结算和奖励反馈
- 胜利后能看到结果并回到主场景
- 失败后能在同一副本内重置重开
- 同时顺手暴露框架中真正已经成熟但 Demo 还没展示出来的实例流程能力

## 约束

- 复用当前主路径：`nano`、`app`、`runtime`、`world`、`gateway`、`connection`
- 不重新引入旧 `session / cluster / component` 模型
- 前端不引入 `node` 构建链路，直接使用原生 `HTML/CSS/JS`
- Demo 重点是“展示框架能力”，不是做大型游戏内容
- 新增导出类型、关键运行路径和并发逻辑保持中文备注

## 目标体验

玩家打开页面后，可以在一个俯视角沙盒地图中完成以下动作：

- 连接角色进入主城/野外场景
- 通过按钮或键盘移动角色
- 看到怪物自动追击
- 发起普通攻击和技能攻击
- 看到背包、邮件、经济、Buff、技能、任务等服务快照
- 触发世界广播
- 进入一个副本实例并体验独立场景
- 在副本内完成清怪推进、Boss 击杀、胜负结算和奖励领取
- 失败后重置副本，胜利后回到主场景继续游玩
- 断开后原地重连并恢复状态
- 查看运行时诊断信息与场景事件积压信息

## 总体方案

采用单进程结构：

1. Go 启动 `app.App` / `runtime.Runtime`
2. 在内存中装配演示世界、主场景和副本模板场景
3. 使用自定义浏览器连接实现 `connection.Connection`
4. HTTP 提供控制接口和状态查询接口
5. SSE 把运行时输出的 JSON 事件推到浏览器
6. 静态前端负责渲染地图、状态面板和操作按钮

这样做的原因：

- 仓库当前没有前端工程，不值得为了 Demo 再引入一套构建系统
- `runtime` 现有对外消息已经是 JSON，天然适合经 SSE 直接透传
- `connection.Connection` 抽象很薄，适合在 Demo 层接一个浏览器会话桥

## 后端结构

建议新增 `examples/demo/webmmo` 目录，职责如下：

- `main.go`
  - 负责启动 Demo 进程
- `demo.go`
  - 负责装配运行时、场景、怪物驱动、演示数据和 HTTP Server
- `session.go`
  - 负责浏览器会话、玩家 ID 分配、连接管理和 SSE 事件缓冲
- `connection.go`
  - 提供浏览器连接实现，桥接 `runtime -> SSE`
- `handlers.go`
  - 提供 `/api/...` 接口与静态资源挂载
- `state.go`
  - 负责把运行时快照整理成前端可直接消费的统一状态结构
- `demo_test.go`
  - 覆盖会话接入、动作调用、状态查询和重连
- `static/index.html`
  - 页面结构
- `static/style.css`
  - 样式
- `static/app.js`
  - 前端交互与渲染

## 运行时装配

Demo 内提供两类场景：

- 主场景：`starter-zone / starter-field`
  - 玩家出生
  - 怪物巡逻/追击
  - 广播、邮件、掉落、移动、战斗等主要展示在这里完成
- 副本模板：`starter-zone / ruins-template`
  - 用于 `CreateInstance`
  - 玩家进入后能看到独立场景 ID，证明实例能力
  - 挂接一份演示用副本流程脚本，负责首波小怪、Boss 波、结算和重置

怪物 AI 继续使用 `world.Scene.AddDriver` 机制，不发明额外系统。这样能直接展示场景 Tick 与 Driver 的工作方式。

副本小游戏优先复用运行时现有实例底座：

- `CreateInstance`
- `StartInstanceEncounter`
- `AdvanceInstanceWave`
- `CompleteInstanceBoss`
- `FailInstanceEncounter`
- `ResetInstanceEncounter`
- `BroadcastInstanceResult`
- `CloseInstanceRoom`

也就是说，玩法层只需要把“什么时候开波、什么时候判胜负、什么时候回城”编排起来，不需要另造一套副本状态机。

## 浏览器会话模型

为避免真实 WebSocket 依赖，Demo 使用三层桥接：

1. 浏览器先通过 HTTP 创建或恢复会话
2. 服务端为该会话生成一个浏览器连接对象
3. 运行时通过 `Connection.Send([]byte)` 输出事件
4. 浏览器通过 SSE 订阅这些输出

会话需要维护：

- `sessionID`
- `playerID`
- 当前活动连接
- 最近事件缓冲
- 是否断线

这样可以显式演示：

- 首次接入 `ConnectPlayer`
- 主动断开 `DisconnectPlayer`
- 原地恢复 `ReconnectPlayer`

## HTTP / SSE 接口

接口保持少量且直接：

- `POST /api/session/connect`
  - 创建会话并接入玩家
- `POST /api/session/reconnect`
  - 复用现有玩家状态重连
- `POST /api/session/disconnect`
  - 断开当前连接
- `GET /api/session/events`
  - SSE 事件流
- `GET /api/state`
  - 返回前端统一状态快照
- `POST /api/action/move`
  - 调用 `MovePlayer`
- `POST /api/action/attack`
  - 调用 `AttackActor`
- `POST /api/action/cast`
  - 调用 `CastSkill`
- `POST /api/action/mail-reward`
  - 投递演示奖励邮件
- `POST /api/action/broadcast`
  - 发送演示广播
- `POST /api/action/instance`
  - 创建并进入实例
- `POST /api/action/instance/reset`
  - 失败后重置当前副本
- `POST /api/action/instance/leave`
  - 关闭当前副本并回到主场景

为了保持交互顺畅，移动、攻击、施法这类高频动作主要依赖 SSE 增量事件同步；只有副本结算、房间关闭、邮件奖励等需要整体快照纠偏的动作才主动补一次 `/api/state`。

SSE 除现有场景事件外，还需要显式渲染这些高层玩法事件：

- 副本开始
- 波次推进
- Boss 击杀
- 副本失败
- 副本重置
- 副本结果广播
- 副本关闭/回城

所有接口都围绕“一个演示玩家”工作，不扩展成正式登录系统。

## 前端展示

前端用一个单页展示三个区域：

- 主视图
  - 网格地图
  - 玩家、怪物、掉落物可视化
- 操作区
  - 连接、重连、移动、攻击、施法、进本、断线等按钮
  - 副本进行中时切换成“重置 / 结算后回城”的小游戏控制区
- 侧边信息区
  - 背包、邮件、经济、技能、Buff、任务、诊断数据
  - 副本目标、当前波次、Boss、状态、奖励摘要

渲染不追求像素美术，重点是：

- 玩家能看懂角色位置变化
- 能看懂场景切换和实例切换
- 能看到运行时事件持续流入
- 能在不看终端日志的情况下理解“我现在要做什么、打到哪一步、赢了还是输了”

## 统一状态结构

后端不把前端逼着自己拼多个接口，而是输出一个演示专用视图模型，至少包含：

- 会话信息
- 玩家信息
- 当前 `SceneSnapshot`
- 最近事件列表
- 背包快照
- 邮件列表
- 数值/经济/技能/Buff/任务/成就快照
- 组队/公会摘要
- 运行时 `Diagnostics`
- 当前命中的副本元数据与流程摘要

副本摘要建议至少包含：

- `instanceId`
- `sceneTemplateId`
- `sceneId`
- `status`
- `currentWave / totalWaves`
- `bossId`
- `objective`
- `rewardPreview`
- `canReset`
- `canLeave`

这样前端才能直接把它渲染成小游戏 HUD，而不是继续靠 `sceneId` 或事件列表去猜当前阶段。

另外，场景快照中的 `Actors` 输出顺序应稳定化。否则前端目标列表、选怪状态和画布渲染会受到 map 遍历顺序影响，造成“同一时刻刷新后列表顺序乱跳”的体验问题。

这样前端逻辑会明显更简单，也更像框架的“管理面板 + 游玩视图”。

## 测试策略

按 TDD 做最小覆盖：

- 会话接入后能拿到玩家和场景状态
- 动作接口会驱动运行时变化
- SSE/事件缓冲能收到运行时推送
- 断开后重连能恢复同一玩家状态
- 进本后 `state` 返回新的实例场景
- 进本后 `state` 返回副本流程摘要
- 清空第一波怪物后会推进到 Boss 波
- 击杀 Boss 后会进入胜利态、发奖励并允许回城
- 副本失败后允许重置，并能恢复模板怪物
- 关闭副本后玩家会回到主场景

不为前端 DOM 写复杂自动化；后端行为和统一状态模型才是这个 Demo 的稳定核心。

## 风险与边界

- 当前 `transport/ws_server.go` 不是完整 WS 实现，所以不走 WS
- 如果某些服务快照需要额外初始化，Demo 只展示已经稳定可用的能力
- 这轮先做单人副本小游戏，不把多人协作 UI 一起并进来
- 页面视觉保持克制，不为了炫技引入重资源
