# Nano TypeScript SDK（Cocos Creator / Web）

`NanoClient.ts` 是不依赖 Cocos 场景节点的 TypeScript SDK，适合 Cocos Creator 3.x，也可以直接用于普通浏览器页面。它只使用标准 `WebSocket`，把文件复制到项目脚本目录后即可连接 Nano。

```ts
import { NanoClient } from "./NanoClient";

const nano = new NanoClient({
  url: "ws://127.0.0.1:8080/game",
  playerId: "hero",
});

nano.on("connected", () => console.log("Nano connected"));
nano.on("heartbeat", (rtt) => console.log(`rtt=${rtt}ms`));
nano.on("snapshot", (snapshot) => {
  const p = nano.predictedPosition;
  // 用 p 更新本地玩家，用 snapshot.actors 更新远端节点。
  console.log(snapshot.sceneId, p);
});

nano.connect();

// Cocos 输入事件中：
nano.sendInput(1, 0);
nano.sendSkill("slash", "slime-1");
```

SDK 已包含：

- WebSocket 连接、自动重连和心跳超时；
- 登录、移动、技能、拾取、组队、副本和返回命令；
- 本地预测、确认序号、未确认输入重放和权威纠偏；
- 远端实体位置插值辅助函数；
- 类型化事件注册和取消监听。

将 `heartbeatIntervalMs` 设为 `0` 可以关闭应用层心跳；将 `heartbeatTimeoutMs` 设为 `0` 可以只发送心跳而不因超时主动断开。

Cocos/Web SDK 与 Godot SDK 使用同一套 Nano JSON Envelope，因此服务器和游戏规则不需要分叉。正式项目应把 `playerId` 换成登录服务返回的身份，并在服务端接入真实 `auth.Authenticator`。

浏览器页面和 WebSocket 服务不在同一域名时，服务端还需要在 `transport.WebSocketConfig.OriginPatterns` 中明确配置页面来源；同源部署不需要额外配置。

注意：仓库的 [Web MMO Demo](../../examples/demo/webmmo/README.md) 是另一条 HTTP/SSE 示例路径，用来展示可选 Runtime 服务；它不使用本 SDK。

## 回合制战斗

回合制命令与实时命令共用同一套 Envelope，因此不需要为回合制单独实现连接、心跳和重连。完整规则见 [回合制战斗接入](../../docs/turn_based.md)。

```ts
import { NanoClient } from "./NanoClient";

const nano = new NanoClient({
  url: "ws://127.0.0.1:8081/game",
  playerId: "hero",
});

// 回合状态是权威真相：每次收到都覆盖本地缓存并通知表现层。
nano.on("turnState", (state) => {
  console.log(`第 ${state.round} 回合，轮到 ${state.currentActorId}`);
  if (state.ended) {
    console.log(`战斗结束：${state.outcome}`);
  }
});

nano.connect();

// 1. 端侧评测出评级后，先提交评级。
//    低风险场景直接传评级字符串；高风险场景应当传素材标识，由服务端复核。
nano.sendTurnRating("perfect");

// 2. 再提交行动。伤害由服务端裁定，客户端不传数值。
nano.sendTurnAction("slime", "skill", "skill-a");

// 3. 用访问器驱动表现层。
if (nano.needsRetry) {
  // 评级为 pending：这次评测没把握，请重试。不计失败、不耗回合。
  showRetryHint();
} else if (nano.isMyTurn) {
  openSkillPanel();
}
```

### 回合制 API

| 成员 | 用途 |
| --- | --- |
| `sendTurnRating(effectId)` | 提交当前行动者的评级；必须在行动之前 |
| `sendTurnAction(targetId, kind, skillId?)` | 提交行动；`kind` 为 `"basic"` 或 `"skill"` |
| `on("turnState", handler)` | 收到服务端回合状态时触发 |
| `turnState` | 最近一次收到的回合状态 |
| `isMyTurn` | 当前是否轮到本机玩家行动 |
| `needsRetry` | 最近一次评级是否为"待定，需要重试" |
| `turnParticipant(actorId)` | 按 actorId 查参战者状态 |

### 三条必须遵守的约定

1. **评级必须在行动之前提交。** 服务端在结算伤害时同步读取评级，没有评级就提交行动会被拒绝且不消耗回合。
2. **`pending` 不是失败。** 它表示"这次评测没把握，请重试"：不计失败、不耗回合、不消耗额度，应当提示重试而不是播放失败表现。
3. **以 `turnState` 为准，不要依赖事件流推进状态。** 服务端事件通道在消费不及时会丢弃事件，断线重连后也可能错过中间事件；状态推送保证客户端总能收敛到正确的当前回合。

### 敌方回合期间的状态推送

敌方回合由服务端 Tick 自动推进，这期间服务端会持续推送中间状态（`currentSide` 为 `"enemy"`），直到轮到玩家或战斗结束。

因此**不要把单次 `isMyTurn === true` 当成"已经稳定"**：它可能是敌方回合开始前残留的上一条状态。表现层应当在 `turnState` 事件里按 `currentSide` 与 `ended` 驱动界面，而不是自己推断回合切换时机。

### 验证

服务端侧的可运行参考是 `world/turn` 的测试；客户端侧把本 SDK 接到你自己的
回合制服务端后，用同样的链路（登录开战 → 待定重试 → 正常结算 → 零伤害 → 越权拒绝 → 战斗结束）
跑一遍即可。

```bash
go run ./examples/turnserver &
node sdk/cocos/verify_turn.mjs
```

它需要 Node 22+（使用内置 `WebSocket`，无额外依赖），只用于验证协议与 SDK 行为，不是 SDK 的一部分。
