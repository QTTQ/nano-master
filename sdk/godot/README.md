# Nano Godot SDK

`NanoClient.gd` 是一个不依赖具体场景节点的 Godot 4 客户端 SDK。把文件复制到自己的 Godot 项目后，作为节点加入场景树即可自动轮询；也可以在自己的循环里调用 `poll(delta)`。

它和 `examples/demo/godot/main.gd` 的关系是：Demo 是完整玩法参考，SDK 是只保留连接与同步职责的可复用组件。已经有自己的 Godot 网络层时不必重复引入 SDK；新项目通常直接复制 SDK 更省事。

```gdscript
var nano := NanoClient.new()

func _ready() -> void:
	nano.url = "ws://127.0.0.1:8080/game"
	nano.player_id = "hero"
	nano.snapshot_received.connect(_on_snapshot)
	nano.heartbeat_received.connect(_on_rtt)
	add_child(nano)
	nano.connect_to_server()

func _on_snapshot(snapshot: Dictionary) -> void:
	$Player.position = nano.predicted_position * 32.0

func _unhandled_key_input(event: InputEvent) -> void:
	if event.is_action_pressed("ui_right"):
		nano.send_input(1, 0)
	if event.is_action_pressed("ui_accept"):
		nano.send_skill("slash", "slime-1")
```

SDK 已包含：

- `WebSocketPeer` 连接、关闭和延迟自动重连；
- 应用层心跳与 RTT 事件；
- 登录、移动、技能、拾取、组队、副本和返回命令；
- 本地移动预测、确认序号、未确认输入重放和服务端纠偏；
- 远端实体位置插值辅助函数；
- `snapshot_received`、`message_received`、`protocol_error` 等事件。

如果不需要应用层心跳，可将 `heartbeat_interval` 设为 `0`；服务端仍可用 `IdleTimeout` 按实际协议流量做空闲剔除。

协议仍然是 WebSocket 文本帧中的 JSON Envelope，不需要客户端自行实现私有包头和长度解析。完整协议字段见 [Godot 客户端接入](../../docs/godot_client.md)。
