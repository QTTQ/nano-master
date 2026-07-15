extends Node2D

const CELL_SIZE := 32.0
var socket := WebSocketPeer.new()
var player_id := "demo-hero"
var sequence := 0
var predicted := Vector2.ZERO
var rendered := Vector2.ZERO
var pending: Array[Dictionary] = []
var logged_in := false
var actors: Dictionary = {}

@onready var player: ColorRect = $Player
@onready var status: Label = $Status

func _ready() -> void:
	var error := socket.connect_to_url("ws://127.0.0.1:8080/game")
	status.text = "Connecting" if error == OK else "Connection failed: %s" % error

func _process(delta: float) -> void:
	socket.poll()
	read_messages()
	if socket.get_ready_state() == WebSocketPeer.STATE_OPEN:
		if not logged_in:
			send_envelope("login", {"playerId": player_id})
			logged_in = true
		status.text = "Connected | arrows/WASD move | predicted sequence %d" % sequence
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
	var command := {"playerId": player_id, "sequence": sequence, "moveX": movement.x, "moveY": movement.y}
	pending.append(command)
	predicted += Vector2(movement)
	send_envelope("input", command)

func send_envelope(message_type: String, payload: Dictionary) -> void:
	socket.send_text(JSON.stringify({"type": message_type, "payload": payload}))

func capture_skill() -> void:
	if not Input.is_action_just_pressed("ui_accept"):
		return
	sequence += 1
	send_envelope("skill", {"playerId": player_id, "sequence": sequence, "targetId": "slime", "skillId": "slash"})

func read_messages() -> void:
	while socket.get_available_packet_count() > 0:
		var message = JSON.parse_string(socket.get_packet().get_string_from_utf8())
		if message is Dictionary and message.get("type") == "snapshot":
			reconcile(message.get("payload", {}))

func reconcile(snapshot: Dictionary) -> void:
	var acknowledged := int(snapshot.get("acknowledgedSequence", 0))
	var authority: Dictionary = snapshot.get("player", {})
	predicted = Vector2(float(authority.get("x", 0)), float(authority.get("y", 0)))
	var remaining: Array[Dictionary] = []
	for command in pending:
		if int(command.get("sequence", 0)) > acknowledged:
			remaining.append(command)
			predicted += Vector2(float(command.get("moveX", 0)), float(command.get("moveY", 0)))
	pending = remaining
	update_actors(snapshot.get("actors", []))

func update_actors(states: Array) -> void:
	var visible := {}
	for state in states:
		if not state is Dictionary:
			continue
		var actor_id := str(state.get("id", ""))
		if actor_id == "" or actor_id == player_id:
			continue
		visible[actor_id] = true
		if not actors.has(actor_id):
			var node := ColorRect.new()
			node.size = Vector2(24, 24)
			node.color = Color(1, 0.35, 0.25) if state.get("kind") == "monster" else Color(0.4, 1, 0.5)
			add_child(node)
			actors[actor_id] = node
		var position_data: Dictionary = state.get("position", {})
		actors[actor_id].position = Vector2(float(position_data.get("x", 0)), float(position_data.get("y", 0))) * CELL_SIZE + Vector2(460, 250)
		actors[actor_id].visible = bool(state.get("alive", true))
	for actor_id in actors.keys():
		if not visible.has(actor_id):
			actors[actor_id].queue_free()
			actors.erase(actor_id)
