# hack-day-open-world

## Server

From the `server` directory, run `go run ./cmd/server`. The WebSocket endpoint is `ws://localhost:8080/ws`. Connect with `websocat ws://localhost:8080/ws` and send `{"type":"join"}` to receive a `welcome` message containing your ID, starting chunk, and available character choices. Characters are stored in `world.db`; set `GAME_DB` to use a different SQLite path. Set `GAME_CHARACTER_OPTIONS` to use a different character options JSON file.

Create a character by sending `{"type":"create_character","name":"Ada","gender":"female","age_band":"18-30","career":"blacksmith"}`. Valid choices are loaded from `data/character_options.json` at startup. The server responds with `character_created`, or `error` when a choice is invalid. Save the welcome `id` and include it in a later join, such as `{"type":"join","id":"<saved-id>"}`, to load the persisted character in the next session.

Press Ctrl+C in the server terminal to stop it. The server closes connected clients and waits for the game loop and connection handlers to finish.

After the welcome, the server sends `state` messages 20 times per second, filtered to entities in the player's 3×3 chunk area. It streams those nine chunks as `chunk` messages and sends `chunk_unload` when a chunk leaves the area. The viewer follows these server updates. Send `{"type":"input","x":1,"z":0}` to move along the x axis; input remains active until you send a new direction. Send `{"type":"input","x":0,"z":0}` to stop. Directions longer than one are normalized, and positions use world units. Connect a second client to see nearby players in the state updates.

Clients may request terrain with `{"type":"chunk","cx":0,"cz":0}` when the chunk is within their current 3×3 area. The response has `type`, `cx`, `cz`, and `h` (32 rows of 32 heights, indexed as `h[z][x]`). Chunks use the server's world seed and are cached in a bounded in-memory LRU. Chunk coordinates are limited to ±1,000,000; a client that cannot receive its queued chunk responses is disconnected.

The Wanderer (`id: "wanderer"`, `kind: "npc"`) appears in state updates at `(2, 0)`. Within 3 world units, send `{"type":"interact","id":"wanderer"}` to receive `dialogue` with text and options. Reply with `{"type":"choose","opt":0}` using the zero-based option index. An invalid index repeats the current dialogue; a goodbye or a choice made after walking out of range ends it with `dialogue_end`.

## Quests and loot

Invite a connected player with `{"type":"party_invite","id":"<player-id>"}`. The target receives `party_invite` with a `party_id`; accept it using `{"type":"party_accept","party_id":"<party-id>"}` or decline it with `{"type":"party_decline","party_id":"<party-id>"}`. Wait for `party_update` before starting a quest. The leader can invite up to two other players. A connected player can also start a quest alone. Start the default quest with `{"type":"start_quest"}`, or select one with `{"type":"start_quest","definition_id":"bridge_repair"}`.

Party members receive `quest_node` messages with a `quest_id`, `node_id`, prompt, choices, and an `available` flag per choice. Career, age band, and owned-item requirements are checked by the server. Submit an available choice using `{"type":"quest_choice","quest_id":"<quest-id>","node_id":"<node-id>","choice":0}`. Each member votes once at each node; the server waits for all votes, selects the majority choice, and uses the party leader's vote to break a tie. `quest_vote_progress` reports how many votes have arrived. Every terminal node chooses one loot category. The server generates and randomly assigns exactly one item to each member from that category; each member receives their own reward in `quest_result`. Rewards are added to the connected character's runtime inventory. Disconnecting during a quest cancels it and disbands the party.

The default quest graph and loot tables are JSON embedded from `server/internal/quest/data/quests.json` and `loot_tables.json`. To load external files at startup, set both `GAME_QUESTS` and `GAME_LOOT_TABLES` to their paths. The loader rejects malformed graphs, unreachable nodes, cycles, missing loot categories, and decisions without an unrestricted fallback choice.

## Godot viewer

1. Start the Go server as described above and leave it running.
2. Open `godot/project.godot` in Godot 4.5 or newer and press F6 (or F5) to run the scene.
3. Use WASD or the arrow keys to move. Your player is cyan, other players are pink, and the Wanderer is gold. Press E near the Wanderer, then click a dialogue option.

The viewer connects to `ws://127.0.0.1:8080/ws` and builds meshes from server-supplied nearby chunks. Run a second viewer to see another player. Movement and dialogue are controlled by the server.

For an automated headless check, leave the server running and run `godot --headless --path godot --script res://m7_check.gd` from the repository root. It checks the connection, terrain, movement snapshots, and dialogue.
