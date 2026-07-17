extends Node2D

const CELL_SIZE := 32.0
var socket := WebSocketPeer.new()
var player_id := "demo-hero"
var sequence := 0
var predicted := Vector2.ZERO
var rendered := Vector2.ZERO
var pending: Array[Dictionary] = []
var logged_in := false
var awaiting_login_snapshot := false
var actors: Dictionary = {}
var drops: Dictionary = {}
var nearest_drop_id := ""
var active_target_id := ""
var reconnect_after := 0.0
var exit_when_player_visible := false
var test_drop_reconcile := false

@onready var player: ColorRect = $Player
@onready var status: Label = $Status

func _ready() -> void:
	apply_command_line()
	if test_drop_reconcile:
		call_deferred("run_drop_reconcile_test")
		return
	connect_server()

func apply_command_line() -> void:
	for argument in OS.get_cmdline_user_args():
		if argument.begins_with("--player-id="):
			player_id = argument.trim_prefix("--player-id=")
		elif argument == "--exit-when-player-visible":
			exit_when_player_visible = true
		elif argument == "--test-drop-reconcile":
			test_drop_reconcile = true

func connect_server() -> void:
	socket = WebSocketPeer.new()
	var error := socket.connect_to_url("ws://127.0.0.1:8080/game")
	status.text = "Connecting" if error == OK else "Connection failed: %s" % error
	logged_in = false
	awaiting_login_snapshot = false
	reconnect_after = 1.0

func _process(delta: float) -> void:
	if test_drop_reconcile:
		return
	socket.poll()
	read_messages()
	if socket.get_ready_state() == WebSocketPeer.STATE_CLOSED:
		reconnect_after -= delta
		if reconnect_after <= 0.0:
			connect_server()
		return
	if socket.get_ready_state() == WebSocketPeer.STATE_OPEN:
		if not logged_in:
			send_envelope("login", {"playerId": player_id})
			logged_in = true
			awaiting_login_snapshot = true
		status.text = "Connected | arrows/WASD move | predicted sequence %d" % sequence
		if not awaiting_login_snapshot:
			capture_input()
			capture_skill()
	rendered = rendered.lerp(predicted, min(1.0, delta * 15.0))
	player.position = rendered * CELL_SIZE + Vector2(460, 250)

func capture_input() -> void:
	var movement := Vector2i(
		int(Input.is_action_just_pressed("ui_right")) - int(Input.is_action_just_pressed("ui_left")),
		int(Input.is_action_just_pressed("ui_down")) - int(Input.is_action_just_pressed("ui_up"))
	)
	if movement == Vector2i.ZERO:
		return
	sequence += 1
	var command := {
		"playerId": player_id,
		"sequence": sequence,
		"moveX": movement.x,
		"moveY": movement.y,
	}
	pending.append(command)
	predicted += Vector2(movement)
	send_envelope("input", command)

func send_envelope(message_type: String, payload: Dictionary) -> void:
	socket.send_text(JSON.stringify({"type": message_type, "payload": payload}))

func capture_skill() -> void:
	if not Input.is_action_just_pressed("ui_accept") or active_target_id == "":
		return
	sequence += 1
	send_envelope("skill", {
		"playerId": player_id,
		"sequence": sequence,
		"targetId": active_target_id,
		"skillId": "slash",
	})

func read_messages() -> void:
	while socket.get_available_packet_count() > 0:
		var message = JSON.parse_string(socket.get_packet().get_string_from_utf8())
		if message is Dictionary and message.get("type") == "snapshot":
			reconcile(message.get("payload", {}))
		elif message is Dictionary and message.get("type") == "party":
			var party_state: Dictionary = message.get("payload", {})
			status.text = "Party: %s" % str(party_state.get("members", []))

func reconcile(snapshot: Dictionary) -> void:
	var recovering := awaiting_login_snapshot
	status.text = "Scene: %s | resource: %s | inventory: %s" % [
		snapshot.get("sceneId", ""),
		snapshot.get("resource", 0),
		str(snapshot.get("inventory", {})),
	]
	var instance_state = snapshot.get("instance")
	if instance_state is Dictionary:
		status.text += " | wave %s | completed %s" % [
			instance_state.get("wave", 1),
			instance_state.get("completed", false),
		]
	var acknowledged := int(snapshot.get("acknowledgedSequence", 0))
	sequence = max(sequence, acknowledged)
	var authority: Dictionary = snapshot.get("player", {})
	predicted = Vector2(float(authority.get("x", 0)), float(authority.get("y", 0)))
	var remaining: Array[Dictionary] = []
	for command in pending:
		if int(command.get("sequence", 0)) > acknowledged:
			remaining.append(command)
			predicted += Vector2(float(command.get("moveX", 0)), float(command.get("moveY", 0)))
	pending = remaining
	if recovering:
		awaiting_login_snapshot = false
		resend_pending_inputs()
	var actor_states = snapshot.get("actors", [])
	update_actors(actor_states if actor_states is Array else [])
	var drop_states = snapshot.get("drops", [])
	update_drops(drop_states if drop_states is Array else [])

func resend_pending_inputs() -> void:
	for command in pending:
		send_envelope("input", command)

func update_actors(states: Array) -> void:
	var visible := {}
	active_target_id = ""
	for state in states:
		if not state is Dictionary:
			continue
		var actor_id := str(state.get("id", ""))
		if actor_id == "" or actor_id == player_id:
			continue
		visible[actor_id] = true
		if exit_when_player_visible and state.get("kind") == "player":
			print("MULTIPLAYER_READY:%s:%s" % [player_id, actor_id])
			get_tree().quit()
			return
		if (
			state.get("kind") == "monster"
			and bool(state.get("alive", true))
			and active_target_id == ""
		):
			active_target_id = actor_id
		if not actors.has(actor_id):
			var node := ColorRect.new()
			node.size = Vector2(24, 24)
			node.color = Color(1, 0.35, 0.25) if state.get("kind") == "monster" else Color(0.4, 1, 0.5)
			add_child(node)
			actors[actor_id] = node
		var position_data: Dictionary = state.get("position", {})
		actors[actor_id].position = Vector2(
			float(position_data.get("x", 0)),
			float(position_data.get("y", 0)),
		) * CELL_SIZE + Vector2(460, 250)
		actors[actor_id].visible = bool(state.get("alive", true))
	for actor_id in actors.keys():
		if not visible.has(actor_id):
			actors[actor_id].queue_free()
			actors.erase(actor_id)

func update_drops(states: Array) -> void:
	var visible := {}
	nearest_drop_id = ""
	var nearest_distance := INF
	for state in states:
		if not state is Dictionary:
			continue
		var drop_id := str(state.get("id", ""))
		if drop_id == "":
			continue
		visible[drop_id] = true
		if not drops.has(drop_id):
			var node := ColorRect.new()
			node.size = Vector2(14, 14)
			node.color = Color(1, 0.85, 0.15)
			add_child(node)
			drops[drop_id] = node
			status.text = "Dropped: %s" % state.get("itemId", "item")
		var position_data: Dictionary = state.get("position", {})
		var grid_position := Vector2(
			float(position_data.get("x", 0)),
			float(position_data.get("y", 0)),
		)
		drops[drop_id].position = grid_position * CELL_SIZE + Vector2(465, 255)
		var distance := predicted.distance_squared_to(grid_position)
		if distance < nearest_distance:
			nearest_distance = distance
			nearest_drop_id = drop_id
	for drop_id in drops.keys():
		if not visible.has(drop_id):
			drops[drop_id].queue_free()
			drops.erase(drop_id)

func _unhandled_key_input(event: InputEvent) -> void:
	if event is InputEventKey and event.pressed and not event.echo and event.keycode == KEY_G:
		send_envelope("party", {"playerId": player_id, "action": "join"})
	if event is InputEventKey and event.pressed and not event.echo and event.keycode == KEY_I:
		sequence += 1
		send_envelope("instance", {"playerId": player_id, "sequence": sequence, "instanceId": "cave-run"})
	if event is InputEventKey and event.pressed and not event.echo and event.keycode == KEY_R:
		sequence += 1
		send_envelope("return", {"playerId": player_id, "sequence": sequence})
	if (
		event is InputEventKey
		and event.pressed
		and not event.echo
		and event.keycode == KEY_E
		and nearest_drop_id != ""
	):
		request_pickup()

func request_pickup(send_request := true) -> void:
	if nearest_drop_id == "":
		return
	sequence += 1
	if send_request:
		send_envelope("pickup", {"playerId": player_id, "sequence": sequence, "dropId": nearest_drop_id})

func run_drop_reconcile_test() -> void:
	update_drops([
		{"id": "drop-a", "itemId": "coin", "position": {"x": 1, "y": 1}},
		{"id": "drop-b", "itemId": "gem", "position": {"x": 2, "y": 2}},
	])
	update_drops([
		{"id": "drop-b", "itemId": "gem", "position": {"x": 4, "y": 3}},
	])
	if drops.has("drop-a"):
		push_error("missing authoritative drop remained visible")
		get_tree().quit(1)
		return
	var expected_position := Vector2(4, 3) * CELL_SIZE + Vector2(465, 255)
	if not drops.has("drop-b") or drops["drop-b"].position != expected_position:
		push_error("authoritative drop position was not updated")
		get_tree().quit(1)
		return
	request_pickup(false)
	if not drops.has("drop-b"):
		push_error("pickup removed drop before server confirmation")
		get_tree().quit(1)
		return
	print("DROP_RECONCILE_OK")
	get_tree().quit()
