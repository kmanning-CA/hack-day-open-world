package net

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/kmanning-CA/hack-day-open-world/server/internal/game"
	"github.com/kmanning-CA/hack-day-open-world/server/internal/world"
)

func TestWelcomeAndDisconnect(t *testing.T) {
	server := httptest.NewServer(&Server{Game: game.New(), Chunks: world.NewCache(42)})
	defer server.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.WriteJSON(ClientMessage{Type: "hello"}); err != nil {
		t.Fatal(err)
	}
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	var welcome WelcomeMessage
	if err := conn.ReadJSON(&welcome); err != nil {
		t.Fatal(err)
	}
	if welcome.Type != "welcome" || welcome.ID == "" || welcome.Chunk.Type != "chunk" || welcome.Chunk.Heights[0][0] < 0 || welcome.Chunk.Heights[0][0] > 1 {
		t.Fatalf("invalid welcome: type=%q id=%q chunk=%q", welcome.Type, welcome.ID, welcome.Chunk.Type)
	}
	if err := conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := conn.ReadMessage(); err == nil {
		t.Fatal("expected server to close")
	}
}

func TestTwoPlayersSeeMovementAndDisconnect(t *testing.T) {
	g := game.New()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go g.Run(ctx)
	server := httptest.NewServer(&Server{Game: g, Chunks: world.NewCache(42)})
	defer server.Close()
	connect := func() (*websocket.Conn, WelcomeMessage) {
		conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := conn.WriteJSON(ClientMessage{Type: "hello"}); err != nil {
			t.Fatal(err)
		}
		conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		var welcome WelcomeMessage
		if err := conn.ReadJSON(&welcome); err != nil {
			t.Fatal(err)
		}
		return conn, welcome
	}
	first, a := connect()
	defer first.Close()
	second, b := connect()
	defer second.Close()
	if err := first.WriteJSON(ClientMessage{Type: "input", X: 1}); err != nil {
		t.Fatal(err)
	}
	waitFor := func(conn *websocket.Conn, predicate func([]game.Entity) bool) {
		t.Helper()
		for {
			var snap SnapshotMessage
			if err := conn.ReadJSON(&snap); err != nil {
				t.Fatal(err)
			}
			if snap.Type == "snap" && predicate(snap.Entities) {
				return
			}
		}
	}
	moving := func(entities []game.Entity) bool {
		foundA, foundB := false, false
		for _, e := range entities {
			if e.ID == a.ID && e.X > 0 {
				foundA = true
			}
			if e.ID == b.ID {
				foundB = true
			}
		}
		return foundA && foundB
	}
	waitFor(first, moving)
	waitFor(second, moving)
	first.Close()
	waitFor(second, func(entities []game.Entity) bool { return len(entities) == 2 && entities[1].ID == b.ID })
}

func TestRequiresHello(t *testing.T) {
	server := httptest.NewServer(&Server{})
	defer server.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.WriteJSON(ClientMessage{Type: "input"}); err != nil {
		t.Fatal(err)
	}
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, _, err := conn.ReadMessage(); err == nil {
		t.Fatal("expected connection to close without hello")
	}
}

func TestChunkRequest(t *testing.T) {
	server := httptest.NewServer(&Server{Game: game.New(), Chunks: world.NewCache(42)})
	defer server.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	if err := conn.WriteJSON(ClientMessage{Type: "hello"}); err != nil {
		t.Fatal(err)
	}
	var welcome WelcomeMessage
	if err := conn.ReadJSON(&welcome); err != nil {
		t.Fatal(err)
	}
	if err := conn.WriteJSON(ClientMessage{Type: "chunk", CX: -1, CZ: 1}); err != nil {
		t.Fatal(err)
	}
	var chunk ChunkMessage
	if err := conn.ReadJSON(&chunk); err != nil {
		t.Fatal(err)
	}
	if chunk.Type != "chunk" || chunk.CX != -1 || chunk.CZ != 1 || chunk.Heights != world.GenChunk(42, -1, 1) {
		t.Fatalf("unexpected chunk response: type=%q coords=(%d,%d)", chunk.Type, chunk.CX, chunk.CZ)
	}
}

func TestDialogueOverWebSocket(t *testing.T) {
	server := httptest.NewServer(&Server{Game: game.New(), Chunks: world.NewCache(42)})
	defer server.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	if err := conn.WriteJSON(ClientMessage{Type: "hello"}); err != nil {
		t.Fatal(err)
	}
	var welcome WelcomeMessage
	if err := conn.ReadJSON(&welcome); err != nil {
		t.Fatal(err)
	}
	if err := conn.WriteJSON(ClientMessage{Type: "interact", ID: "wanderer"}); err != nil {
		t.Fatal(err)
	}
	var first DialogueMessage
	if err := conn.ReadJSON(&first); err != nil {
		t.Fatal(err)
	}
	if first.Type != "dlg" || len(first.Options) != 3 {
		t.Fatalf("bad first dialogue: %+v", first)
	}
	invalid := 99
	if err := conn.WriteJSON(ClientMessage{Type: "choose", Opt: &invalid}); err != nil {
		t.Fatal(err)
	}
	var repeat DialogueMessage
	if err := conn.ReadJSON(&repeat); err != nil {
		t.Fatal(err)
	}
	if repeat.Text != first.Text {
		t.Fatal("invalid choice changed the dialogue")
	}
	choice := 0
	if err := conn.WriteJSON(ClientMessage{Type: "choose", Opt: &choice}); err != nil {
		t.Fatal(err)
	}
	var next DialogueMessage
	if err := conn.ReadJSON(&next); err != nil {
		t.Fatal(err)
	}
	if next.Type != "dlg" || next.Text == first.Text || len(next.Options) != 2 {
		t.Fatalf("bad branch: %+v", next)
	}
	choice = 1
	if err := conn.WriteJSON(ClientMessage{Type: "choose", Opt: &choice}); err != nil {
		t.Fatal(err)
	}
	var end DialogueEndMessage
	if err := conn.ReadJSON(&end); err != nil {
		t.Fatal(err)
	}
	if end.Type != "dlg_end" {
		t.Fatalf("expected dialogue end, got %q", end.Type)
	}
}

func TestShutdownRejectsNewConnections(t *testing.T) {
	handler := &Server{Game: game.New(), Chunks: world.NewCache(42)}
	server := httptest.NewServer(handler)
	defer server.Close()
	if err := handler.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := handler.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	conn, resp, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if conn != nil {
		conn.Close()
	}
	if err == nil || resp == nil || resp.StatusCode != 503 {
		t.Fatalf("expected 503, got response %v, error %v", resp, err)
	}
}
