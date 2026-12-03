# hack-day-open-world

## Server

From the `server` directory, run `go run ./cmd/server`. The WebSocket endpoint is `ws://localhost:8080/ws`. Connect with `websocat ws://localhost:8080/ws` and send `{"type":"join"}` to receive a `welcome` message containing your ID, starting chunk, and available character choices. Characters are stored in `world.db`; set `GAME_DB` to use a different SQLite path. Set `GAME_CHARACTER_OPTIONS` to use a different character options JSON file.

Create a character by sending `{"type":"create_character","name":"Ada","gender":"female","age_band":"18-30","career":"blacksmith"}`. Valid choices are loaded from `data/character_options.json` at startup. The server responds with `character_created`, or `error` when a choice is invalid. Save the welcome `id` and include it in a later join, such as `{"type":"join","id":"<saved-id>"}`, to load the persisted character in the next session.

Press Ctrl+C in the server terminal to stop it. The server closes connected clients and waits for the game loop and connection handlers to finish.

After the welcome, the server sends `state` messages 20 times per second, filtered to entities in the player's 3×3 chunk area. It streams those nine chunks as `chunk` messages and sends `chunk_unload` when a chunk leaves the area. The viewer follows these server updates. Send `{"type":"input","x":1,"z":0}` to move along the x axis; input remains active until you send a new direction. Send `{"type":"input","x":0,"z":0}` to stop. Directions longer than one are normalized, and positions use world units. Connect a second client to see nearby players in the state updates.

Clients may request terrain with `{"type":"chunk","cx":0,"cz":0}` when the chunk is within their current 3×3 area. The response has `type`, `cx`, `cz`, and `h` (32 rows of 32 heights, indexed as `h[z][x]`). Chunks use the server's world seed and are cached in a bounded in-memory LRU. Chunk coordinates are limited to ±1,000,000; a client that cannot receive its queued chunk responses is disconnected.

The Wanderer (`id: "wanderer"`, `kind: "npc"`) appears in state updates at `(2, 0)`. Within 3 world units, send `{"type":"interact","id":"wanderer"}` to receive `dialogue` with text and options. Reply with `{"type":"choose","opt":0}` using the zero-based option index. An invalid index repeats the current dialogue; a goodbye or a choice made after walking out of range ends it with `dialogue_end`.

## M3 two-player quest

Invite a connected player with `{"type":"party_invite","id":"<player-id>"}`. The target receives `party_invite` with a `party_id`; accept it using `{"type":"party_accept","party_id":"<party-id>"}`. A party has one leader and a maximum of two members in this phase. The leader starts the hardcoded bridge quest with `{"type":"start_quest"}`. Both members receive the same `quest_node` with a `quest_id`, prompt, and two choices. Either member can submit the party's single choice using `{"type":"quest_choice","quest_id":"<quest-id>","choice":0}` (or choice `1`). The first valid submitted choice resolves the decision, and both members receive the same `quest_result`. Disconnecting during a quest cancels it and disbands the party. Voting, one-player parties, three-player parties, JSON-defined quests, and loot are part of M4 and later.

## Godot viewer

1. Start the Go server as described above and leave it running.
2. Open `godot/project.godot` in Godot 4.5 or newer and press F6 (or F5) to run the scene.
3. Use WASD or the arrow keys to move. Your player is cyan, other players are pink, and the Wanderer is gold. Press E near the Wanderer, then click a dialogue option.

The viewer connects to `ws://127.0.0.1:8080/ws` and builds meshes from server-supplied nearby chunks. Run a second viewer to see another player. Movement and dialogue are controlled by the server.

For an automated headless check, leave the server running and run `godot --headless --path godot --script res://m7_check.gd` from the repository root. It checks the connection, terrain, movement snapshots, and dialogue.
