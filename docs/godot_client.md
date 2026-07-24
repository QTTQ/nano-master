# Godot 客户端接入

本页说明 Godot 客户端怎样连接 Nano、发送输入、接收权威快照，以及实现预测、插值、纠偏和断线重连。

完整可运行代码与可复用组件：

- [Godot 客户端](../examples/demo/godot/main.gd)
- [可复用 Godot SDK](../sdk/godot/NanoClient.gd) 与 [SDK 说明](../sdk/godot/README.md)
- [Go 会话服务](../examples/demo/godot/server/main.go)
- [协议封装](../godot/codec.go) 与 [协议类型](../godot/protocol.go)

`examples/demo/godot/main.gd` 是完整 Demo 的玩法客户端，`sdk/godot/NanoClient.gd` 是可复制的连接层。两者都不是服务端的额外依赖；如果你的项目已有自己的 Godot 网络层，只需要遵循本页协议即可。

## 1. 客户端与服务端各负责什么

Godot 客户端负责：

- 读取键盘、手柄和触屏输入。
- 本地预测自己的移动。
- 根据相邻快照插值显示其他玩家和怪物。
- 根据服务端快照创建、更新和删除节点。

Go 服务端负责：

- 校验玩家身份和命令序号。
- 在固定 Tick 内处理移动、碰撞、技能和伤害。
- 决定 AOI 中哪些实体对玩家可见。
- 返回最终位置、生命、资源、掉落和副本状态。

客户端不能提交伤害、生命值或最终坐标，只能提交“向哪里走”“使用哪个技能”这类意图。

## 2. 建立 WebSocket

如果是新项目，优先复制 [NanoClient.gd](../sdk/godot/NanoClient.gd)，它已经封装连接、重连、心跳、命令序号和预测纠偏。下面的手写 `WebSocketPeer` 代码适合需要自定义网络层的项目。

Go 侧统一使用托管传输：

```go
handler := transport.NewManagedWebSocketHandler(transport.WebSocketConfig{
	MaxConnections:       256,
	MaxConnectionsPerIP:  32,
	OutboundQueueSize:    64,
	WriteTimeout:         2 * time.Second,
	SlowClientTimeout:    500 * time.Millisecond,
	IdleTimeout:          20 * time.Second,
}, func(ctx context.Context, conn *transport.ManagedWebSocketConn) {
	// 在这里读取 Envelope，绑定玩家会话并路由命令。
})

server := transport.NewWSServer(":8080", "/game", handler)
if err := server.Start(ctx); err != nil {
	log.Fatal(err)
}
defer server.Stop(context.Background())
```

Godot 侧：

```gdscript
var socket := WebSocketPeer.new()

func connect_server() -> void:
	var error := socket.connect_to_url("ws://127.0.0.1:8080/game")
	if error != OK:
		push_error("WebSocket connect failed: %s" % error)

func _process(_delta: float) -> void:
	socket.poll()
	while socket.get_available_packet_count() > 0:
		var text := socket.get_packet().get_string_from_utf8()
		var message = JSON.parse_string(text)
		if message is Dictionary:
			handle_message(message)
```

## 3. 统一消息格式

全部消息使用同一种 Envelope：

```json
{
  "type": "input",
  "payload": {
    "playerId": "hero",
    "sequence": 1,
    "moveX": 1,
    "moveY": 0
  }
}
```

Godot 发送函数：

```gdscript
func send_envelope(message_type: String, payload: Dictionary) -> void:
	socket.send_text(JSON.stringify({
		"type": message_type,
		"payload": payload,
	}))
```

## 3.1 应用层心跳

WebSocket 控制帧由底层库自动处理，Nano 另外提供应用层心跳，用来刷新会话在线时间和测量 RTT：

```gdscript
socket.send_text(JSON.stringify({
	"type": "heartbeat",
	"payload": {"clientTime": Time.get_ticks_msec()},
}))
```

服务端返回 `heartbeat_ack`，负载包含原样回传的 `clientTime` 和服务端 `serverTime`。SDK 已经自动发送和处理心跳。

## 4. 客户端命令

| type | 用途 | 必要字段 |
| --- | --- | --- |
| `login` | 登录或重连 | `playerId` |
| `input` | 单格正交移动 | `playerId`、`sequence`、`moveX`、`moveY` |
| `skill` | 使用内容技能 | `playerId`、`sequence`、`targetId`、`skillId` |
| `pickup` | 拾取权威掉落 | `playerId`、`sequence`、`dropId` |
| `party` | 轻量队伍动作 | `playerId`、`action` |
| `instance` | 进入内容副本 | `playerId`、`sequence`、`instanceId` |
| `return` | 完成副本后返回 | `playerId`、`sequence` |
| `heartbeat` | 刷新在线状态并测量 RTT | `clientTime` |

登录：

```gdscript
send_envelope("login", {"playerId": player_id})
```

移动：

```gdscript
sequence += 1
var command := {
	"playerId": player_id,
	"sequence": sequence,
	"moveX": 1,
	"moveY": 0,
}
send_envelope("input", command)
```

技能：

```gdscript
sequence += 1
send_envelope("skill", {
	"playerId": player_id,
	"sequence": sequence,
	"targetId": target_id,
	"skillId": "slash",
})
```

每位玩家的 `sequence` 必须严格递增。服务端会拒绝零、重复或倒序序号。

## 5. 权威快照

服务端返回 `snapshot`：

```json
{
  "type": "snapshot",
  "payload": {
    "sceneId": "field",
    "tick": 42,
    "acknowledgedSequence": 7,
    "player": {"x": 4, "y": 3},
    "health": 100,
    "resource": 18,
    "alive": true,
    "actors": [],
    "drops": [],
    "inventory": {}
  }
}
```

重要字段：

- `acknowledgedSequence`：服务端已经处理完成的最大玩家命令序号。
- `player`：自己的最终权威位置。
- `actors`：当前 AOI 内应该存在的实体全集。
- `drops`：当前客户端应该显示的权威掉落全集。
- `instance`：进入副本后才会出现的波次和完成状态。

`actors` 和 `drops` 是当前集合，不只是增量。快照中已经消失的 ID，客户端必须删除对应节点。

## 6. 本地预测与纠偏

发送移动前先保存命令并立即更新预测位置：

```gdscript
pending.append(command)
predicted += Vector2(
	float(command.get("moveX", 0)),
	float(command.get("moveY", 0)),
)
```

收到快照后按固定顺序处理：

```gdscript
func reconcile(snapshot: Dictionary) -> void:
	var acknowledged := int(snapshot.get("acknowledgedSequence", 0))
	var authority: Dictionary = snapshot.get("player", {})
	predicted = Vector2(
		float(authority.get("x", 0)),
		float(authority.get("y", 0)),
	)

	var remaining: Array[Dictionary] = []
	for command in pending:
		if int(command.get("sequence", 0)) > acknowledged:
			remaining.append(command)
			predicted += Vector2(
				float(command.get("moveX", 0)),
				float(command.get("moveY", 0)),
			)
	pending = remaining
```

也就是：

1. 回到服务端权威位置。
2. 删除已确认输入。
3. 重放仍未确认输入。
4. 将画面位置平滑靠近新的预测位置。

其他玩家和怪物不做本地预测，只对相邻两份权威快照进行插值。Godot 中可以为每个远端 Actor 保存目标位置：

```gdscript
var actor_targets: Dictionary = {}

func apply_actor_snapshot(actor_id: String, position_data: Dictionary) -> void:
	actor_targets[actor_id] = Vector2(
		float(position_data.get("x", 0)),
		float(position_data.get("y", 0)),
	) * CELL_SIZE

func interpolate_remote_actors(delta: float) -> void:
	for actor_id in actor_targets:
		if actors.has(actor_id):
			actors[actor_id].position = actors[actor_id].position.lerp(
				actor_targets[actor_id],
				min(1.0, delta * 12.0),
			)
```

在 `_process(delta)` 中调用 `interpolate_remote_actors(delta)`。Actor 离开 AOI 时同时删除节点和 `actor_targets[actor_id]`。

## 7. AOI 实体和掉落同步

每次快照先记录本次出现的 ID：

```gdscript
var visible := {}
for state in states:
	var actor_id := str(state.get("id", ""))
	visible[actor_id] = true
	# 创建或更新节点。

for actor_id in actors.keys():
	if not visible.has(actor_id):
		actors[actor_id].queue_free()
		actors.erase(actor_id)
```

掉落使用同样逻辑。不要在按下拾取键时立即删除节点，等服务端快照确认掉落消失后再删除，否则拾取失败会造成客户端与服务端不一致。

## 8. 断线重连

推荐流程：

1. WebSocket 关闭后延迟重连。
2. 使用同一个 `playerId` 再次发送 `login`。
3. 等待第一份恢复快照。
4. 使用快照纠正场景和位置。
5. 重发仍未确认的输入。

服务端必须确保同一玩家同一时刻只有一个有效连接代次，旧连接不能继续写状态。参考实现位于 `examples/demo/godot/server/session.go`。

## 9. 接入验收

静态检查：

```bash
gdlint examples/demo/godot/main.gd
```

掉落纠偏自测：

```bash
godot --headless --path examples/demo/godot -- --test-drop-reconcile
```

双客户端 AOI：

```bash
godot --headless --path examples/demo/godot -- --player-id=hero-a --exit-when-player-visible
godot --headless --path examples/demo/godot -- --player-id=hero-b --exit-when-player-visible
```

双方都输出 `MULTIPLAYER_READY` 才算通过。
