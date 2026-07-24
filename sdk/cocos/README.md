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
