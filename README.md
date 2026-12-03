# hack-day-open-world

## Server

From the `server` directory, run `go run ./cmd/server`. The WebSocket endpoint is `ws://localhost:8080/ws`. Connect with `websocat ws://localhost:8080/ws` and send `{"t":"hello"}` to receive a `welcome` message containing your ID and starting chunk.

After the welcome, the server sends `snap` messages 20 times per second. Send `{"t":"input","x":1,"z":0}` to move along the x axis; input remains active until you send a new direction. Send `{"t":"input","x":0,"z":0}` to stop. Directions longer than one are normalized, and positions use world units. Connect a second client to see both players in the snapshots.
