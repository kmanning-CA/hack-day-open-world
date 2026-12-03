package net

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/kmanning-CA/hack-day-open-world/server/internal/character"
	"github.com/kmanning-CA/hack-day-open-world/server/internal/game"
	"github.com/kmanning-CA/hack-day-open-world/server/internal/quest"
	"github.com/kmanning-CA/hack-day-open-world/server/internal/world"
)

func readMessageType(conn *websocket.Conn, wanted string, target any) error {
	for {
		var message map[string]json.RawMessage
		if err := conn.ReadJSON(&message); err != nil {
			return err
		}
		var messageType string
		if err := json.Unmarshal(message["type"], &messageType); err != nil {
			return err
		}
		if messageType != wanted {
			continue
		}
		encoded, err := json.Marshal(message)
		if err != nil {
			return err
		}
		return json.Unmarshal(encoded, target)
	}
}

func openTestCharacterStore(t *testing.T) (*character.Store, character.Options) {
	t.Helper()
	options := character.Options{
		Genders:  []string{"female", "male", "nonbinary"},
		AgeBands: []string{"10-18", "18-30", "50-70"},
		Careers:  []string{"blacksmith", "carpenter"},
	}
	store, err := character.Open(filepath.Join(t.TempDir(), "characters.db"), options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store, options
}

func TestWelcomeAndDisconnect(t *testing.T) {
	server := httptest.NewServer(&Server{Game: game.New(), Chunks: world.NewCache(42)})
	defer server.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.WriteJSON(ClientMessage{Type: "join"}); err != nil {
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
		if err := conn.WriteJSON(ClientMessage{Type: "join"}); err != nil {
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
			if snap.Type == "state" && predicate(snap.Entities) {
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

func TestRequiresJoin(t *testing.T) {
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
		t.Fatal("expected connection to close without join")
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
	if err := conn.WriteJSON(ClientMessage{Type: "join"}); err != nil {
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
	for {
		if err := conn.ReadJSON(&chunk); err != nil {
			t.Fatal(err)
		}
		if chunk.CX == -1 && chunk.CZ == 1 {
			break
		}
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
	if err := conn.WriteJSON(ClientMessage{Type: "join"}); err != nil {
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
	if err := readMessageType(conn, "dialogue", &first); err != nil {
		t.Fatal(err)
	}
	if first.Type != "dialogue" || len(first.Options) != 3 {
		t.Fatalf("bad first dialogue: %+v", first)
	}
	invalid := 99
	if err := conn.WriteJSON(ClientMessage{Type: "choose", Opt: &invalid}); err != nil {
		t.Fatal(err)
	}
	var repeat DialogueMessage
	if err := readMessageType(conn, "dialogue", &repeat); err != nil {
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
	if err := readMessageType(conn, "dialogue", &next); err != nil {
		t.Fatal(err)
	}
	if next.Type != "dialogue" || next.Text == first.Text || len(next.Options) != 2 {
		t.Fatalf("bad branch: %+v", next)
	}
	choice = 1
	if err := conn.WriteJSON(ClientMessage{Type: "choose", Opt: &choice}); err != nil {
		t.Fatal(err)
	}
	var end DialogueEndMessage
	if err := readMessageType(conn, "dialogue_end", &end); err != nil {
		t.Fatal(err)
	}
	if end.Type != "dialogue_end" {
		t.Fatalf("expected dialogue end, got %q", end.Type)
	}
}

func TestCharacterCreateAndReconnect(t *testing.T) {
	store, options := openTestCharacterStore(t)
	handler := &Server{Game: game.New(), Chunks: world.NewCache(42), Characters: store}
	server := httptest.NewServer(handler)
	defer server.Close()
	url := "ws" + strings.TrimPrefix(server.URL, "http")

	first, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatal(err)
	}
	first.SetReadDeadline(time.Now().Add(5 * time.Second))
	if err := first.WriteJSON(ClientMessage{Type: "join"}); err != nil {
		t.Fatal(err)
	}
	var welcome WelcomeMessage
	if err := first.ReadJSON(&welcome); err != nil {
		t.Fatal(err)
	}
	if welcome.Type != "welcome" || welcome.Character != nil || len(welcome.CharacterOptions.Careers) != len(options.Careers) {
		t.Fatalf("unexpected initial welcome: %+v", welcome)
	}
	request := ClientMessage{Type: "create_character", Name: "Ada", Gender: "female", AgeBand: "18-30", Career: "blacksmith"}
	if err := first.WriteJSON(request); err != nil {
		t.Fatal(err)
	}
	var created CharacterMessage
	if err := readMessageType(first, "character_created", &created); err != nil {
		t.Fatal(err)
	}
	if created.Character.ID != welcome.ID || created.Character.Name != request.Name {
		t.Fatalf("unexpected created character: %+v", created.Character)
	}
	_ = first.Close()

	deadline := time.Now().Add(5 * time.Second)
	for {
		handler.mu.Lock()
		active := handler.sessions[welcome.ID] != nil
		handler.mu.Unlock()
		if !active {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("closed session was not released")
		}
		time.Sleep(10 * time.Millisecond)
	}

	second, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	second.SetReadDeadline(time.Now().Add(5 * time.Second))
	if err := second.WriteJSON(ClientMessage{Type: "join", ID: welcome.ID}); err != nil {
		t.Fatal(err)
	}
	var resumed WelcomeMessage
	if err := second.ReadJSON(&resumed); err != nil {
		t.Fatal(err)
	}
	if resumed.ID != welcome.ID || resumed.Character == nil || resumed.Character.Name != "Ada" {
		t.Fatalf("saved character did not reload: %+v", resumed)
	}
}

func TestDuplicateCharacterSessionIsRejected(t *testing.T) {
	store, _ := openTestCharacterStore(t)
	const playerID = "saved-character-id"
	if err := store.Create(context.Background(), character.Character{
		ID: playerID, Name: "Ada", Gender: "female", AgeBand: "18-30", Career: "blacksmith",
	}); err != nil {
		t.Fatal(err)
	}
	handler := &Server{Game: game.New(), Chunks: world.NewCache(42), Characters: store}
	server := httptest.NewServer(handler)
	defer server.Close()
	url := "ws" + strings.TrimPrefix(server.URL, "http")

	first, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	first.SetReadDeadline(time.Now().Add(5 * time.Second))
	if err := first.WriteJSON(ClientMessage{Type: "join", ID: playerID}); err != nil {
		t.Fatal(err)
	}
	var welcome WelcomeMessage
	if err := first.ReadJSON(&welcome); err != nil {
		t.Fatal(err)
	}
	if welcome.Character == nil {
		t.Fatal("saved character was not loaded")
	}

	second, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	second.SetReadDeadline(time.Now().Add(5 * time.Second))
	if err := second.WriteJSON(ClientMessage{Type: "join", ID: playerID}); err != nil {
		t.Fatal(err)
	}
	var rejection ErrorMessage
	if err := second.ReadJSON(&rejection); err != nil {
		t.Fatal(err)
	}
	if rejection.Type != "error" || rejection.Message != "character already connected" {
		t.Fatalf("unexpected duplicate-session response: %+v", rejection)
	}

	handler.mu.Lock()
	activeConn := handler.sessions[playerID]
	handler.mu.Unlock()
	if activeConn == nil {
		t.Fatal("duplicate login displaced the active session")
	}
}

func TestTwoPlayerQuestEndToEnd(t *testing.T) {
	handler := &Server{Game: game.New(), Chunks: world.NewCache(42)}
	server := httptest.NewServer(handler)
	defer server.Close()
	url := "ws" + strings.TrimPrefix(server.URL, "http")
	connect := func() (*websocket.Conn, WelcomeMessage) {
		t.Helper()
		conn, _, err := websocket.DefaultDialer.Dial(url, nil)
		if err != nil {
			t.Fatal(err)
		}
		conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		if err := conn.WriteJSON(ClientMessage{Type: "join"}); err != nil {
			conn.Close()
			t.Fatal(err)
		}
		var welcome WelcomeMessage
		if err := conn.ReadJSON(&welcome); err != nil {
			conn.Close()
			t.Fatal(err)
		}
		return conn, welcome
	}
	first, firstWelcome := connect()
	defer first.Close()
	second, secondWelcome := connect()
	defer second.Close()

	if err := first.WriteJSON(ClientMessage{Type: "party_invite", ID: secondWelcome.ID}); err != nil {
		t.Fatal(err)
	}
	var invite game.PartyEvent
	if err := readMessageType(second, "party_invite", &invite); err != nil {
		t.Fatal(err)
	}
	if invite.From != firstWelcome.ID || invite.PartyID == "" {
		t.Fatalf("unexpected invite: %+v", invite)
	}
	var pending game.PartyEvent
	if err := readMessageType(first, "party_update", &pending); err != nil {
		t.Fatal(err)
	}
	if err := second.WriteJSON(ClientMessage{Type: "party_accept", PartyID: invite.PartyID}); err != nil {
		t.Fatal(err)
	}
	var firstParty, secondParty game.PartyEvent
	if err := readMessageType(first, "party_update", &firstParty); err != nil {
		t.Fatal(err)
	}
	if err := readMessageType(second, "party_update", &secondParty); err != nil {
		t.Fatal(err)
	}
	if err := first.WriteJSON(ClientMessage{Type: "start_quest"}); err != nil {
		t.Fatal(err)
	}
	var firstNode, secondNode quest.Event
	if err := readMessageType(first, "quest_node", &firstNode); err != nil {
		t.Fatal(err)
	}
	if err := readMessageType(second, "quest_node", &secondNode); err != nil {
		t.Fatal(err)
	}
	if firstNode.QuestID == "" || firstNode.QuestID != secondNode.QuestID || len(firstNode.Choices) != 5 {
		t.Fatalf("party members received different quest nodes: %+v and %+v", firstNode, secondNode)
	}
	choice := 3
	if err := second.WriteJSON(ClientMessage{Type: "quest_choice", QuestID: firstNode.QuestID, NodeID: secondNode.NodeID, Choice: &choice}); err != nil {
		t.Fatal(err)
	}
	if err := first.WriteJSON(ClientMessage{Type: "quest_choice", QuestID: firstNode.QuestID, NodeID: firstNode.NodeID, Choice: &choice}); err != nil {
		t.Fatal(err)
	}
	var firstResult, secondResult quest.Event
	if err := readMessageType(first, "quest_result", &firstResult); err != nil {
		t.Fatal(err)
	}
	if err := readMessageType(second, "quest_result", &secondResult); err != nil {
		t.Fatal(err)
	}
	if firstResult.Outcome != "ferry_built" || secondResult.Outcome != firstResult.Outcome || len(firstResult.Loot) != 1 || len(secondResult.Loot) != 1 || firstResult.Loot[0].Category != secondResult.Loot[0].Category {
		t.Fatalf("party members received different quest results: %+v and %+v", firstResult, secondResult)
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
