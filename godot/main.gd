extends Node3D

const CHUNK_SIZE := 32
const HEIGHT_SCALE := 8.0
const SERVER_URL := "ws://127.0.0.1:8080/ws"
const CAMERA_DISTANCE := 9.487
const CAMERA_MOUSE_SENSITIVITY := 0.003
const CAMERA_MIN_PITCH := deg_to_rad(-70.0)
const CAMERA_MAX_PITCH := deg_to_rad(75.0)

var socket := WebSocketPeer.new()
var connected := false
var player_id := ""
var chunks := {}
var requested := {}
var request_queue: Array[Vector2i] = []
var chunk_nodes := {}
var entity_nodes := {}
var player_position := Vector3.ZERO
var last_input := Vector2.ZERO
var last_running := false
var input_sent := false
var request_timer := 0.0
var camera_yaw := 0.0
var camera_pitch := deg_to_rad(18.435)

var terrain_root: Node3D
var entities_root: Node3D
var camera: Camera3D
var status_label: Label
var dialogue_panel: PanelContainer
var dialogue_title: Label
var dialogue_text: Label
var dialogue_options: VBoxContainer


func _ready() -> void:
	Input.mouse_mode = Input.MOUSE_MODE_VISIBLE
	_build_scene()
	var error := socket.connect_to_url(SERVER_URL)
	if error != OK:
		status_label.text = "Could not connect. Start the server first."
	else:
		status_label.text = "Connecting to the world..."


func _process(delta: float) -> void:
	socket.poll()
	var state := socket.get_ready_state()
	if state == WebSocketPeer.STATE_OPEN:
		if not connected:
			connected = true
			_send({"t": "hello"})
		while socket.get_available_packet_count() > 0:
			var parsed = JSON.parse_string(socket.get_packet().get_string_from_utf8())
			if parsed is Dictionary:
				_handle_message(parsed)
		if player_id != "":
			_send_input()
			_queue_nearby_chunks()
			request_timer -= delta
			if request_timer <= 0.0 and not request_queue.is_empty():
				var coord: Vector2i = request_queue.pop_front()
				_send({"t": "chunk", "cx": coord.x, "cz": coord.y})
				request_timer = 0.15
	elif state == WebSocketPeer.STATE_CLOSED:
		if connected:
			status_label.text = "Disconnected from server. Restart the viewer to reconnect."
			connected = false
		elif player_id == "":
			status_label.text = "Could not connect. Start the server and restart the viewer."
	_update_entities_height()
	_update_camera()


func _unhandled_input(event: InputEvent) -> void:
	if event is InputEventKey and event.pressed and not event.echo:
		if event.keycode == KEY_E and connected:
			_send({"t": "interact", "id": "wanderer"})
		elif event.keycode == KEY_ESCAPE:
			Input.mouse_mode = Input.MOUSE_MODE_VISIBLE
			get_viewport().set_input_as_handled()
		return
	if dialogue_panel.visible:
		return
	if event is InputEventMouseButton and event.pressed and event.button_index == MOUSE_BUTTON_LEFT:
		Input.mouse_mode = Input.MOUSE_MODE_CAPTURED
	elif event is InputEventMouseMotion and Input.mouse_mode == Input.MOUSE_MODE_CAPTURED:
		camera_yaw -= event.relative.x * CAMERA_MOUSE_SENSITIVITY
		camera_pitch = clampf(camera_pitch - event.relative.y * CAMERA_MOUSE_SENSITIVITY, CAMERA_MIN_PITCH, CAMERA_MAX_PITCH)
		get_viewport().set_input_as_handled()


func _update_camera() -> void:
	var target := player_position + Vector3(0, 0.5, -2.0)
	var horizontal_distance := cos(camera_pitch) * CAMERA_DISTANCE
	var offset := Vector3(sin(camera_yaw) * horizontal_distance, sin(camera_pitch) * CAMERA_DISTANCE, cos(camera_yaw) * horizontal_distance)
	camera.position = target + offset
	camera.look_at(target, Vector3.UP)


func _send(message: Dictionary) -> void:
	if socket.get_ready_state() == WebSocketPeer.STATE_OPEN:
		socket.send_text(JSON.stringify(message))


func _send_input() -> void:
	var local_direction := Vector2.ZERO
	var running := false
	if not dialogue_panel.visible:
		local_direction.x = float(Input.is_key_pressed(KEY_D) or Input.is_key_pressed(KEY_RIGHT)) - float(Input.is_key_pressed(KEY_A) or Input.is_key_pressed(KEY_LEFT))
		local_direction.y = float(Input.is_key_pressed(KEY_S) or Input.is_key_pressed(KEY_DOWN)) - float(Input.is_key_pressed(KEY_W) or Input.is_key_pressed(KEY_UP))
		local_direction = local_direction.limit_length(1.0)
		running = Input.is_key_pressed(KEY_SHIFT)
	var direction := Vector2(
		cos(camera_yaw) * local_direction.x + sin(camera_yaw) * local_direction.y,
		-sin(camera_yaw) * local_direction.x + cos(camera_yaw) * local_direction.y
	)
	if not input_sent or direction != last_input or running != last_running:
		_send({"t": "input", "x": direction.x, "z": direction.y, "run": running})
		last_input = direction
		last_running = running
		input_sent = true


func _handle_message(message: Dictionary) -> void:
	match message.get("t", ""):
		"welcome":
			player_id = str(message.get("id", ""))
			status_label.text = "WASD / arrows: move   |   E: talk   |   Click: capture mouse   |   Esc: release"
			_store_chunk(message.get("chunk", {}))
		"chunk":
			_store_chunk(message)
		"snap":
			_update_snapshot(message.get("ents", []))
		"dlg":
			_show_dialogue(message)
		"dlg_end":
			dialogue_panel.hide()


func _queue_nearby_chunks() -> void:
	var cx := floori(player_position.x / CHUNK_SIZE)
	var cz := floori(player_position.z / CHUNK_SIZE)
	for dz in range(-1, 2):
		for dx in range(-1, 2):
			var coord := Vector2i(cx + dx, cz + dz)
			if not requested.has(coord) and not chunks.has(coord):
				requested[coord] = true
				request_queue.append(coord)


func _store_chunk(message: Dictionary) -> void:
	var heights = message.get("h", [])
	if not heights is Array or heights.size() != CHUNK_SIZE:
		return
	for row in heights:
		if not row is Array or row.size() != CHUNK_SIZE:
			return
	var coord := Vector2i(int(message.get("cx", 0)), int(message.get("cz", 0)))
	chunks[coord] = heights
	requested[coord] = true
	# A new chunk supplies the east/south border samples for its neighbors.
	for dz in range(-1, 1):
		for dx in range(-1, 1):
			var neighbor := coord + Vector2i(dx, dz)
			if chunks.has(neighbor):
				_build_chunk_mesh(neighbor)


func _sample_grid(x: int, z: int):
	var cx := floori(float(x) / CHUNK_SIZE)
	var cz := floori(float(z) / CHUNK_SIZE)
	var coord := Vector2i(cx, cz)
	if not chunks.has(coord):
		return null
	return float(chunks[coord][z - cz * CHUNK_SIZE][x - cx * CHUNK_SIZE]) * HEIGHT_SCALE


func _height_at(x: float, z: float) -> float:
	var x0 := floori(x)
	var z0 := floori(z)
	var a = _sample_grid(x0, z0)
	var b = _sample_grid(x0 + 1, z0)
	var c = _sample_grid(x0, z0 + 1)
	var d = _sample_grid(x0 + 1, z0 + 1)
	if a == null:
		return 0.0
	if b == null or c == null or d == null:
		return float(a)
	return lerpf(lerpf(float(a), float(b), x - x0), lerpf(float(c), float(d), x - x0), z - z0)


func _build_chunk_mesh(coord: Vector2i) -> void:
	var surface := SurfaceTool.new()
	surface.begin(Mesh.PRIMITIVE_TRIANGLES)
	var triangles := 0
	for z in range(CHUNK_SIZE):
		for x in range(CHUNK_SIZE):
			var wx := coord.x * CHUNK_SIZE + x
			var wz := coord.y * CHUNK_SIZE + z
			var a = _sample_grid(wx, wz)
			var b = _sample_grid(wx + 1, wz)
			var c = _sample_grid(wx, wz + 1)
			var d = _sample_grid(wx + 1, wz + 1)
			if a == null or b == null or c == null or d == null:
				continue
			var p00 := Vector3(wx, a, wz)
			var p10 := Vector3(wx + 1, b, wz)
			var p01 := Vector3(wx, c, wz + 1)
			var p11 := Vector3(wx + 1, d, wz + 1)
			# Godot treats clockwise triangles as front-facing.
			for vertex in [p00, p10, p01, p10, p11, p01]:
				surface.add_vertex(vertex)
			triangles += 2
	if triangles == 0:
		return
	surface.generate_normals()
	var mesh := surface.commit()
	if not chunk_nodes.has(coord):
		var instance := MeshInstance3D.new()
		var material := StandardMaterial3D.new()
		material.albedo_color = Color("648c55")
		material.roughness = 1.0
		instance.material_override = material
		terrain_root.add_child(instance)
		chunk_nodes[coord] = instance
	chunk_nodes[coord].mesh = mesh


func _update_snapshot(entities: Array) -> void:
	var seen := {}
	for entity in entities:
		if not entity is Dictionary:
			continue
		var id := str(entity.get("id", ""))
		if id == "":
			continue
		seen[id] = true
		if not entity_nodes.has(id):
			var instance := MeshInstance3D.new()
			var capsule := CapsuleMesh.new()
			capsule.radius = 0.45
			capsule.height = 1.8
			instance.mesh = capsule
			var material := StandardMaterial3D.new()
			material.albedo_color = Color("e2aa57") if entity.get("kind", "") == "npc" else (Color("69d7e8") if id == player_id else Color("e87682"))
			instance.material_override = material
			entities_root.add_child(instance)
			entity_nodes[id] = instance
		var instance: MeshInstance3D = entity_nodes[id]
		instance.position.x = float(entity.get("x", 0.0))
		instance.position.z = float(entity.get("z", 0.0))
	for id in entity_nodes.keys():
		if not seen.has(id):
			entity_nodes[id].queue_free()
			entity_nodes.erase(id)


func _update_entities_height() -> void:
	for id in entity_nodes:
		var instance: MeshInstance3D = entity_nodes[id]
		instance.position.y = _height_at(instance.position.x, instance.position.z) + 0.9
		if id == player_id:
			player_position = instance.position


func _show_dialogue(message: Dictionary) -> void:
	Input.mouse_mode = Input.MOUSE_MODE_VISIBLE
	dialogue_title.text = str(message.get("speaker", ""))
	dialogue_text.text = str(message.get("text", ""))
	for child in dialogue_options.get_children():
		child.queue_free()
	var options: Array = message.get("opts", [])
	for i in range(options.size()):
		var button := Button.new()
		button.text = str(options[i])
		button.pressed.connect(_choose.bind(i))
		dialogue_options.add_child(button)
	dialogue_panel.show()


func _choose(index: int) -> void:
	_send({"t": "choose", "opt": index})


func _build_scene() -> void:
	terrain_root = Node3D.new()
	add_child(terrain_root)
	entities_root = Node3D.new()
	add_child(entities_root)
	var light := DirectionalLight3D.new()
	light.rotation_degrees = Vector3(-55, -35, 0)
	light.shadow_enabled = true
	add_child(light)
	var environment := WorldEnvironment.new()
	var sky := Environment.new()
	sky.background_mode = Environment.BG_COLOR
	sky.background_color = Color("87b9d9")
	sky.ambient_light_source = Environment.AMBIENT_SOURCE_COLOR
	sky.ambient_light_color = Color("c7dcf0")
	sky.ambient_light_energy = 0.7
	environment.environment = sky
	add_child(environment)
	camera = Camera3D.new()
	camera.current = true
	add_child(camera)
	var canvas := CanvasLayer.new()
	add_child(canvas)
	var hud := Control.new()
	hud.set_anchors_and_offsets_preset(Control.PRESET_FULL_RECT)
	hud.mouse_filter = Control.MOUSE_FILTER_IGNORE
	canvas.add_child(hud)
	status_label = Label.new()
	status_label.position = Vector2(20, 18)
	status_label.mouse_filter = Control.MOUSE_FILTER_IGNORE
	status_label.add_theme_font_size_override("font_size", 18)
	status_label.add_theme_color_override("font_color", Color.WHITE)
	status_label.add_theme_color_override("font_shadow_color", Color.BLACK)
	status_label.add_theme_constant_override("shadow_offset_x", 2)
	status_label.add_theme_constant_override("shadow_offset_y", 2)
	hud.add_child(status_label)
	dialogue_panel = PanelContainer.new()
	dialogue_panel.set_anchors_preset(Control.PRESET_BOTTOM_LEFT)
	dialogue_panel.offset_left = 20
	dialogue_panel.offset_top = -240
	dialogue_panel.offset_right = 520
	dialogue_panel.offset_bottom = -20
	hud.add_child(dialogue_panel)
	var box := VBoxContainer.new()
	dialogue_panel.add_child(box)
	dialogue_title = Label.new()
	dialogue_title.add_theme_font_size_override("font_size", 22)
	box.add_child(dialogue_title)
	dialogue_text = Label.new()
	dialogue_text.autowrap_mode = TextServer.AUTOWRAP_WORD_SMART
	box.add_child(dialogue_text)
	dialogue_options = VBoxContainer.new()
	box.add_child(dialogue_options)
	dialogue_panel.hide()
