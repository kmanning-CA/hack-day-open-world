# hack-day-open-world

## Server

From the `server` directory, run `go run ./cmd/server`. The WebSocket endpoint is `ws://localhost:8080/ws`. Connect with `websocat ws://localhost:8080/ws` and send `{"t":"hello"}` to receive a `welcome` message containing your ID, starting chunk, and available character choices. Characters are stored in `world.db`; set `GAME_DB` to use a different SQLite path.

Create a character by sending `{"t":"create_character","name":"Ada","gender":"female","age_band":"18-30","career":"blacksmith"}`. Valid genders are `female`, `male`, and `nonbinary`; age bands are `10-18`, `18-30`, and `50-70`; careers are `blacksmith` and `carpenter`. The server responds with `character_created`, or `error` when a choice is invalid. Save the welcome `id` and include it in a later hello, such as `{"t":"hello","id":"<saved-id>"}`, to load the persisted character in the next session.

Press Ctrl+C in the server terminal to stop it. The server closes connected clients and waits for the game loop and connection handlers to finish.

After the welcome, the server sends `snap` messages 20 times per second, filtered to entities in the player's 3×3 chunk area. It streams those nine chunks as `chunk` messages and sends `chunk_unload` when a chunk leaves the area. The viewer follows these server updates. Send `{"t":"input","x":1,"z":0}` to move along the x axis; input remains active until you send a new direction. Send `{"t":"input","x":0,"z":0}` to stop. Directions longer than one are normalized, and positions use world units. Connect a second client to see nearby players in the snapshots.

Clients may request terrain with `{"t":"chunk","cx":0,"cz":0}` when the chunk is within their current 3×3 area. The response has `t`, `cx`, `cz`, and `h` (32 rows of 32 heights, indexed as `h[z][x]`). Chunks use the server's world seed and are cached in memory. Chunk coordinates are limited to ±1,000,000; a client that cannot receive its queued chunk responses is disconnected.

The Wanderer (`id: "wanderer"`, `kind: "npc"`) appears in snapshots at `(2, 0)`. Within 3 world units, send `{"t":"interact","id":"wanderer"}` to receive `dlg` with text and options. Reply with `{"t":"choose","opt":0}` using the zero-based option index. An invalid index repeats the current dialogue; a goodbye or a choice made after walking out of range ends it with `dlg_end`.

## Godot viewer

1. Start the Go server as described above and leave it running.
2. Open `godot/project.godot` in Godot 4.5 or newer and press F6 (or F5) to run the scene.
3. Use WASD or the arrow keys to move. Your player is cyan, other players are pink, and the Wanderer is gold. Press E near the Wanderer, then click a dialogue option.

The viewer connects to `ws://127.0.0.1:8080/ws` and builds meshes from server-supplied nearby chunks. Run a second viewer to see another player. Movement and dialogue are controlled by the server.

For an automated headless check, leave the server running and run `godot --headless --path godot --script res://m7_check.gd` from the repository root. It checks the connection, terrain, movement snapshots, and dialogue.
