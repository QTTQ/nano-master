# 公开 API 索引

本页是入口索引，精确参数和返回值以代码中的中文 GoDoc 为准。

## nano 根包

- `LoadContent(data)`：严格加载内容包。
- `NewGame(content, interval)`：创建简洁权威引擎。
- `GameEngine.Start/Stop`：管理地图场景生命周期。
- `GameEngine.EnterPlayer`：按地图出生点和默认技能进入玩家。
- `GameEngine.ApplyInput/ApplySkill`：提交 Godot 权威命令。
- `GameEngine.Snapshot`：构造玩家 AOI 快照。
- `NewScene/NewZone/NewWorld`：需要手动装配时使用的 world 入口。

## game

- `Load`、`Content.Validate`、`Content.Clone`。
- `Content.Map/Monster/Skill/AI/DropTable/Instance`。
- `NewParty` 与队伍成员操作。

内容查询返回独立值；修改查询结果不会改变原内容包。

## world

- `NewScene`、`NewSceneFromMapContent`。
- `Scene.Start`、`Scene.Enter`、`Scene.LeaveActor`；Scene 使用非空上下文且单实例只启动一次。
- `Scene.EnqueueSequencedMove/Attack/Skill`。
- `Scene.Snapshot`、`RecentEventsAfter`、`EventWindowStatus`。
- `Scene.SetNavigationGrid/SetAOIRadius/AddDriver`。
- `Scene.TransferActorTo`、`CaptureActorTransferState`。
- `NewMonsterFromContent`、`NewConfiguredAIDriverForMonster`。
- `NewConfiguredDropDriver`、`NewInstanceManager`。

非序号入队 API 返回 `ErrCommandQueueFull`；网络层不得阻塞等待场景队列。
无效、空 ID 或重复 Actor 进入会返回 nil，不能用重复 Enter 覆盖已有权威状态。

## godot

- `Encode/Decode`：JSON Envelope 编解码。
- `ApplyInput/ApplySkill`：把协议命令提交到 Scene。
- `BuildStateSnapshot`：构造 Godot 权威快照。
- `NewPrediction`、`Prediction.Reconcile`：客户端预测纠偏辅助。
- `InterpolatePosition`：渲染插值。

## transport

- `NewWebSocketHandler`：升级并处理 WebSocket 会话。
- `NewWSServer`、`WSServer.Start/Stop`。
- `NewTCPServer`、`TCPServer.Start/Stop`。

服务停止会关闭活动连接并等待处理器退出；超时由调用方上下文控制。

## 可选 app/runtime

- `app.New`、`App.Start/Stop/Done/Runtime`。
- `runtime.New` 与 Runtime 各独立服务入口。
- `ConnectPlayer/ReconnectPlayer/TransferPlayer`。
- 玩家快照、匹配和实例流程。

详细说明见 [optional-runtime.md](./optional-runtime.md)。
