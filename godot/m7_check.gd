extends SceneTree

func _initialize() -> void:
	call_deferred("_check")

func _check() -> void:
	var viewer = load("res://main.tscn").instantiate()
	root.add_child(viewer)
	await create_timer(4.0).timeout
	if viewer.player_id == "" or viewer.chunks.size() < 4 or viewer.chunk_nodes.size() < 4 or not viewer.entity_nodes.has("wanderer"):
		printerr("Viewer failed to connect or build terrain: player=", viewer.player_id, " chunks=", viewer.chunks.size(), " meshes=", viewer.chunk_nodes.size())
		quit(1)
		return
	var start_x: float = viewer.player_position.x
	viewer._send({"type": "input", "x": 1, "z": 0})
	await create_timer(0.5).timeout
	viewer._send({"type": "input", "x": 0, "z": 0})
	if viewer.player_position.x <= start_x:
		printerr("Viewer did not receive movement snapshots")
		quit(1)
		return
	viewer._send({"type": "interact", "id": "wanderer"})
	await create_timer(0.5).timeout
	if not viewer.dialogue_panel.visible:
		printerr("Viewer did not receive NPC dialogue")
		quit(1)
		return
	print("Viewer connected, streamed chunks, displayed entities, movement and dialogue")
	quit(0)
