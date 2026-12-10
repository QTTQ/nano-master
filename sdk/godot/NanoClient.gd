extends Node
class_name NanoClient

## NanoClient 是 Nano Godot 协议的轻量客户端 SDK。
## 它只负责连接、心跳、命令序号、预测纠偏和快照事件，不承载具体场景节点或 UI。

signal connected_to_server
signal disconnected_from_server
signal connection_state_changed(state: int)
signal snapshot_received(snapshot: Dictionary)
signal message_received(message_type: String, payload: Dictionary)
signal heartbeat_received(round_trip_ms: int)
signal protocol_error(message: String)
## turn_state_received 在收到服务端回合状态时触发。
signal turn_state_received(state: Dictionary)

enum ConnectionState {
	DISCONNECTED,
	CONNECTING,
	OPEN,
	RECONNECTING,
}

@export var url := "ws://127.0.0.1:8080/game"
@export var player_id := "demo-hero"
@export var reconnect_delay := 1.0
@export var heartbeat_interval := 5.0
@export var heartbeat_timeout := 15.0

var socket := WebSocketPeer.new()
var state := ConnectionState.DISCONNECTED
var sequence := 0
var authority_position := Vector2.ZERO
var predicted_position := Vector2.ZERO
var pending_inputs: Array[Dictionary] = []
## turn_state 是最近一次收到的回合状态；尚未收到时为空字典。
var turn_state: Dictionary = {}

var _reconnect_after := 0.0
var _heartbeat_elapsed := 0.0
var _silence_elapsed := 0.0
var _awaiting_login_snapshot := false
var _should_reconnect := true

func _ready() -> void:
	set_process(true)

func _process(delta: float) -> void:
	poll(delta)

## poll 推进 WebSocketPeer；如果 SDK 没有作为 Node 加入场景树，可以由宿主循环主动调用。
func poll(delta: float) -> void:
	if socket == null:
		return
	socket.poll()
	_read_messages()
	var ready_state := socket.get_ready_state()
	if ready_state == WebSocketPeer.STATE_OPEN:
		if state != ConnectionState.OPEN:
			_set_state(ConnectionState.OPEN)
			_on_open()
		_heartbeat_elapsed += delta
		_silence_elapsed += delta
		if heartbeat_interval > 0.0 and _heartbeat_elapsed >= heartbeat_interval:
			_send_heartbeat()
			_heartbeat_elapsed = 0.0
		if heartbeat_timeout > 0.0 and _silence_elapsed >= heartbeat_timeout:
			_close_socket("heartbeat timeout")
	elif ready_state == WebSocketPeer.STATE_CONNECTING:
		if state == ConnectionState.DISCONNECTED:
			_set_state(ConnectionState.CONNECTING)
	elif ready_state == WebSocketPeer.STATE_CLOSED:
		if state != ConnectionState.DISCONNECTED:
			_set_state(ConnectionState.RECONNECTING if _should_reconnect else ConnectionState.DISCONNECTED)
			if state == ConnectionState.RECONNECTING:
				disconnected_from_server.emit()
		_reconnect_after -= delta
		if _should_reconnect and _reconnect_after <= 0.0:
			connect_to_server()

## connect_to_server 建立连接；pending_inputs 和序号会保留，用于重连后的重发和纠偏。
func connect_to_server(endpoint := "") -> Error:
	if endpoint != "":
		url = endpoint
	_should_reconnect = true
	if socket != null and socket.get_ready_state() != WebSocketPeer.STATE_CLOSED:
		socket.close(1000, "replace connection")
	socket = WebSocketPeer.new()
	var error := socket.connect_to_url(url)
	_reconnect_after = reconnect_delay
	_heartbeat_elapsed = 0.0
	_silence_elapsed = 0.0
	_awaiting_login_snapshot = false
	_set_state(ConnectionState.CONNECTING if error == OK else ConnectionState.RECONNECTING)
	if error != OK:
		protocol_error.emit("WebSocket connect failed: %s" % error)
	return error

## disconnect 停止自动重连并关闭当前连接。
func disconnect() -> void:
	_should_reconnect = false
	_close_socket("client disconnect")
	_set_state(ConnectionState.DISCONNECTED)

## reconnect 重新开启自动重连。
func reconnect() -> Error:
	_should_reconnect = true
	return connect_to_server()

## send_input 发送移动意图，并立即更新本地预测位置。
func send_input(move_x: int, move_y: int) -> int:
	sequence += 1
	var command := {
		"playerId": player_id,
		"sequence": sequence,
		"moveX": move_x,
		"moveY": move_y,
	}
	pending_inputs.append(command)
	predicted_position += Vector2(move_x, move_y)
	_send_envelope("input", command)
	return sequence

## send_skill 发送技能意图；技能规则和伤害由服务端内容包裁定。
func send_skill(skill_id: String, target_id: String) -> int:
	sequence += 1
	_send_envelope("skill", {
		"playerId": player_id,
		"sequence": sequence,
		"targetId": target_id,
		"skillId": skill_id,
	})
	return sequence

## send_pickup 请求拾取一个服务端快照中的掉落。
func send_pickup(drop_id: String) -> int:
	sequence += 1
	_send_envelope("pickup", {
		"playerId": player_id,
		"sequence": sequence,
		"dropId": drop_id,
	})
	return sequence

## send_party 发送轻量队伍动作。
func send_party(action: String) -> void:
	_send_envelope("party", {"playerId": player_id, "action": action})

## send_instance 请求进入一个内容配置副本。
func send_instance(instance_id: String) -> int:
	sequence += 1
	_send_envelope("instance", {
		"playerId": player_id,
		"sequence": sequence,
		"instanceId": instance_id,
	})
	return sequence

## send_return 请求从已完成副本返回大地图。
func send_return() -> int:
	sequence += 1
	_send_envelope("return", {"playerId": player_id, "sequence": sequence})
	return sequence

## send_turn_rating 提交当前行动者的评级。
##
## effect_id 是业务自定义凭证：低风险场景可以直接传评级字符串
## （"perfect" / "good" / "fail" / "pending"），因为评测在端侧完成；
## 高风险场景应当传录音标识或行动令牌，由服务端复核后再解析成评级。
##
## 评级必须在 send_turn_action 之前提交：服务端在结算伤害时同步读取评级，
## 没有评级就提交行动会被拒绝且不消耗回合。
func send_turn_rating(effect_id: String) -> bool:
	return _send_envelope("turn_rating", {"playerId": player_id, "effectId": effect_id})

## send_turn_action 提交当前行动者的行动。
##
## 不传伤害：伤害始终由服务端裁定，客户端只能表达"打谁"和"用哪个技能"。
## 评级为 "pending" 时服务端不会入队也不会推进回合，此时应当提示玩家重念。
func send_turn_action(target_id: String, kind: String, skill_id := "") -> bool:
	var payload := {"playerId": player_id, "targetId": target_id, "kind": kind}
	if skill_id != "":
		payload["skillId"] = skill_id
	return _send_envelope("turn_action", payload)

## is_my_turn 判断当前是否轮到本机玩家行动。
##
## 回合制表现层用它决定是否开放输入：敌方回合与战斗结束后都不应接受操作。
func is_my_turn() -> bool:
	if turn_state.is_empty() or bool(turn_state.get("ended", false)):
		return false
	return String(turn_state.get("currentActorId", "")) == player_id

## needs_retry 判断最近一次评级是否为"待定，需要重念"。
##
## 待定不计失败、不耗回合，应当提示"没听清，请再念一遍"而不是播放失败表现。
func needs_retry() -> bool:
	if turn_state.is_empty() or bool(turn_state.get("ended", false)):
		return false
	return String(turn_state.get("lastRating", "")) == "pending"

## turn_participant 按 actor_id 查找参战者状态；不存在时返回空字典。
func turn_participant(actor_id: String) -> Dictionary:
	var participants: Array = turn_state.get("participants", [])
	for participant in participants:
		if String(participant.get("actorId", "")) == actor_id:
			return participant
	return {}

## last_action 返回最近一次结算的行动明细；尚未结算时返回空字典。
##
## 表现层靠它决定飘字落在谁头上、播放哪种评级反馈：
## 只有伤害数字时，分不清"念错了所以 0 伤害"和"这一回合没出手"。
func last_action() -> Dictionary:
	return turn_state.get("lastAction", {})

## reconcile_snapshot 用服务端权威位置重建预测基线并重放未确认输入。
func reconcile_snapshot(snapshot: Dictionary) -> Vector2:
	var acknowledged := int(snapshot.get("acknowledgedSequence", 0))
	sequence = maxi(sequence, acknowledged)
	var authority: Dictionary = snapshot.get("player", {})
	authority_position = Vector2(
		float(authority.get("x", 0)),
		float(authority.get("y", 0)),
	)
	predicted_position = authority_position
	var remaining: Array[Dictionary] = []
	for command in pending_inputs:
		if int(command.get("sequence", 0)) > acknowledged:
			remaining.append(command)
			predicted_position += Vector2(
				float(command.get("moveX", 0)),
				float(command.get("moveY", 0)),
			)
	pending_inputs = remaining
	return predicted_position

## interpolate_position 对远端实体的两份权威位置做渲染插值。
static func interpolate_position(from: Vector2, to: Vector2, fraction: float) -> Vector2:
	return from.lerp(to, clampf(fraction, 0.0, 1.0))

## is_open 返回当前是否已经完成 WebSocket 握手。
func is_open() -> bool:
	return socket != null and socket.get_ready_state() == WebSocketPeer.STATE_OPEN

func _on_open() -> void:
	_awaiting_login_snapshot = true
	_silence_elapsed = 0.0
	_send_envelope("login", {"playerId": player_id})
	connected_to_server.emit()

func _read_messages() -> void:
	while socket.get_available_packet_count() > 0:
		_silence_elapsed = 0.0
		var message = JSON.parse_string(socket.get_packet().get_string_from_utf8())
		if not message is Dictionary:
			protocol_error.emit("invalid JSON envelope")
			continue
		var message_type := str(message.get("type", ""))
		var payload = message.get("payload", {})
		if not payload is Dictionary:
			protocol_error.emit("invalid payload for %s" % message_type)
			continue
		if message_type == "snapshot":
			reconcile_snapshot(payload)
			if _awaiting_login_snapshot:
				_awaiting_login_snapshot = false
				_resend_pending_inputs()
			snapshot_received.emit(payload)
		elif message_type == "turn_state":
			# 回合状态是权威真相：每次收到都覆盖本地缓存并通知表现层。
			# 回合制不依赖事件流做状态推进，因为服务端事件通道可能丢事件。
			turn_state = payload
			turn_state_received.emit(payload)
		elif message_type == "heartbeat_ack":
			var sent_at := int(payload.get("clientTime", 0))
			if sent_at > 0:
				heartbeat_received.emit(maxi(0, Time.get_ticks_msec() - sent_at))
		message_received.emit(message_type, payload)

func _send_heartbeat() -> void:
	_send_envelope("heartbeat", {"clientTime": Time.get_ticks_msec()})

func _resend_pending_inputs() -> void:
	for command in pending_inputs:
		_send_envelope("input", command)

func _send_envelope(message_type: String, payload: Dictionary) -> bool:
	if not is_open():
		return false
	var error := socket.send_text(JSON.stringify({"type": message_type, "payload": payload}))
	if error != OK:
		protocol_error.emit("WebSocket send failed: %s" % error)
		return false
	return true

func _close_socket(reason: String) -> void:
	if socket != null and socket.get_ready_state() != WebSocketPeer.STATE_CLOSED:
		socket.close(1001, reason)
	_reconnect_after = reconnect_delay

func _set_state(next_state: int) -> void:
	if state == next_state:
		return
	state = next_state
	connection_state_changed.emit(state)
