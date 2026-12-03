// Package net implements the game's WebSocket protocol.
package net

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/kmanning-CA/hack-day-open-world/server/internal/character"
	"github.com/kmanning-CA/hack-day-open-world/server/internal/game"
	"github.com/kmanning-CA/hack-day-open-world/server/internal/npc"
	"github.com/kmanning-CA/hack-day-open-world/server/internal/world"
)

type ClientMessage struct {
	Type         string  `json:"type"`
	X            float64 `json:"x,omitempty"`
	Z            float64 `json:"z,omitempty"`
	Run          bool    `json:"run,omitempty"`
	CX           int64   `json:"cx,omitempty"`
	CZ           int64   `json:"cz,omitempty"`
	ID           string  `json:"id,omitempty"`
	Opt          *int    `json:"opt,omitempty"`
	Name         string  `json:"name,omitempty"`
	Gender       string  `json:"gender,omitempty"`
	AgeBand      string  `json:"age_band,omitempty"`
	Career       string  `json:"career,omitempty"`
	PartyID      string  `json:"party_id,omitempty"`
	QuestID      string  `json:"quest_id,omitempty"`
	NodeID       string  `json:"node_id,omitempty"`
	Choice       *int    `json:"choice,omitempty"`
	DefinitionID string  `json:"definition_id,omitempty"`
}
type ChunkMessage struct {
	Type    string      `json:"type"`
	CX      int64       `json:"cx"`
	CZ      int64       `json:"cz"`
	Heights world.Chunk `json:"h"`
}
type WelcomeMessage struct {
	Type             string               `json:"type"`
	ID               string               `json:"id"`
	Chunk            ChunkMessage         `json:"chunk"`
	Character        *character.Character `json:"character,omitempty"`
	CharacterOptions character.Options    `json:"character_options"`
}
type SnapshotMessage struct {
	Type     string        `json:"type"`
	Entities []game.Entity `json:"ents"`
}
type ChunkUnloadMessage struct {
	Type string `json:"type"`
	CX   int64  `json:"cx"`
	CZ   int64  `json:"cz"`
}
type CharacterMessage struct {
	Type      string              `json:"type"`
	Character character.Character `json:"character"`
}
type ErrorMessage struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}
type DialogueMessage struct {
	Type    string   `json:"type"`
	Speaker string   `json:"speaker"`
	Text    string   `json:"text"`
	Options []string `json:"opts"`
}
type DialogueEndMessage struct {
	Type string `json:"type"`
}

// Server handles WebSocket connections, with one reader and one writer each.
type Server struct {
	Logger     *slog.Logger
	Game       *game.Game
	Chunks     *world.Cache
	Characters *character.Store

	mu          sync.Mutex
	closing     bool
	active      int
	drained     chan struct{}
	connections map[*websocket.Conn]struct{}
	sessions    map[string]*websocket.Conn
}

var upgrader = websocket.Upgrader{} // Default origin check permits same-origin browsers.

func (s *Server) claimSession(id string, conn *websocket.Conn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return false
	}
	if s.sessions == nil {
		s.sessions = make(map[string]*websocket.Conn)
	}
	if _, exists := s.sessions[id]; exists {
		return false
	}
	s.sessions[id] = conn
	return true
}

func (s *Server) releaseSession(id string, conn *websocket.Conn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sessions[id] == conn {
		delete(s.sessions, id)
	}
}

// Shutdown rejects new connections, closes upgraded sockets and waits for all
// handlers, including clients that connected without sending a join message.
func (s *Server) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	s.closing = true
	connections := make([]*websocket.Conn, 0, len(s.connections))
	for conn := range s.connections {
		connections = append(connections, conn)
	}
	drained := s.drained
	active := s.active
	s.mu.Unlock()
	deadline := time.Now().Add(100 * time.Millisecond)
	for _, conn := range connections {
		_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseGoingAway, "server shutting down"), deadline)
		_ = conn.Close()
	}
	if active == 0 {
		return nil
	}
	select {
	case <-drained:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		http.Error(w, "server shutting down", http.StatusServiceUnavailable)
		return
	}
	if s.active == 0 {
		s.drained = make(chan struct{})
	}
	s.active++
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.active--
		if s.active == 0 {
			close(s.drained)
		}
		s.mu.Unlock()
	}()
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		return
	}
	if s.connections == nil {
		s.connections = make(map[*websocket.Conn]struct{})
	}
	s.connections[conn] = struct{}{}
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.connections, conn); s.mu.Unlock() }()
	conn.SetReadLimit(4096)
	var join ClientMessage
	if err := conn.ReadJSON(&join); err != nil || (join.Type != "join" && join.Type != "hello") {
		return
	}
	if s.Game == nil || s.Chunks == nil {
		if s.Logger != nil {
			s.Logger.Error("game or chunk cache is not configured")
		}
		return
	}
	playerID := ""
	var savedCharacter *character.Character
	if join.ID != "" && s.Characters != nil {
		value, err := s.Characters.Get(r.Context(), join.ID)
		if err == nil {
			playerID = join.ID
			savedCharacter = &value
		} else if !errors.Is(err, character.ErrNotFound) {
			if s.Logger != nil {
				s.Logger.Error("load character", "error", err)
			}
			return
		}
	}
	if playerID == "" {
		var id [16]byte
		if _, err := rand.Read(id[:]); err != nil {
			if s.Logger != nil {
				s.Logger.Error("generate player ID", "error", err)
			}
			return
		}
		playerID = hex.EncodeToString(id[:])
	}
	if !s.claimSession(playerID, conn) {
		if s.Logger != nil {
			s.Logger.Warn("duplicate player session rejected", "player_id", playerID)
		}
		writeDone := make(chan struct{})
		go func() {
			defer close(writeDone)
			_ = conn.SetWriteDeadline(time.Now().Add(time.Second))
			_ = conn.WriteJSON(ErrorMessage{Type: "error", Message: "character already connected"})
		}()
		<-writeDone
		return
	}
	defer s.releaseSession(playerID, conn)
	updates := make(chan game.WorldUpdate, 1)
	events := make(chan any, 32)
	responses := make(chan any, 8)
	stop := make(chan struct{})
	writerDone := make(chan struct{})
	ready := make(chan struct{})
	var characterOptions character.Options
	if s.Characters != nil {
		characterOptions = s.Characters.Options()
	}
	welcome := WelcomeMessage{
		Type:             "welcome",
		ID:               playerID,
		Chunk:            ChunkMessage{Type: "chunk", CX: 0, CZ: 0, Heights: s.Chunks.Get(0, 0)},
		Character:        savedCharacter,
		CharacterOptions: characterOptions,
	}
	go func() {
		defer close(writerDone)
		defer conn.Close() // Wake the reader if a write fails.
		write := func(msg any) error {
			if err := conn.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
				return err
			}
			return conn.WriteJSON(msg)
		}
		if err := write(welcome); err != nil {
			return
		}
		close(ready)
		loadedChunks := map[game.ChunkCoord]struct{}{{X: 0, Z: 0}: {}}
		for {
			select {
			case <-stop:
				return
			case update := <-updates:
				if err := write(SnapshotMessage{Type: "state", Entities: update.Entities}); err != nil {
					return
				}
				desiredChunks := make(map[game.ChunkCoord]struct{}, len(update.Chunks))
				for _, coord := range update.Chunks {
					desiredChunks[coord] = struct{}{}
				}
				for coord := range loadedChunks {
					if _, wanted := desiredChunks[coord]; !wanted {
						if err := write(ChunkUnloadMessage{Type: "chunk_unload", CX: coord.X, CZ: coord.Z}); err != nil {
							return
						}
						delete(loadedChunks, coord)
					}
				}
				for coord := range desiredChunks {
					if _, loaded := loadedChunks[coord]; loaded {
						continue
					}
					chunk := ChunkMessage{Type: "chunk", CX: coord.X, CZ: coord.Z, Heights: s.Chunks.Get(coord.X, coord.Z)}
					if err := write(chunk); err != nil {
						return
					}
					loadedChunks[coord] = struct{}{}
				}
			case event := <-events:
				if err := write(event); err != nil {
					return
				}
			case response := <-responses:
				if err := write(response); err != nil {
					return
				}
			}
		}
	}()
	defer func() { close(stop); conn.Close(); <-writerDone }()
	select {
	case <-ready:
	case <-writerDone:
		return
	}
	profile := game.CharacterProfile{}
	if savedCharacter != nil {
		profile = game.CharacterProfile{Career: savedCharacter.Career, AgeBand: savedCharacter.AgeBand}
	}
	sessionID := s.Game.JoinWithUpdates(playerID, updates, events, profile)
	defer s.Game.LeaveSession(playerID, sessionID)
	send := func(response any) bool {
		select {
		case responses <- response:
			return true
		case <-writerDone:
			return false
		default:
			return false
		}
	}
	dialogue := func(node npc.Node) DialogueMessage {
		options := make([]string, len(node.Options))
		for i, option := range node.Options {
			options[i] = option.Text
		}
		return DialogueMessage{Type: "dialogue", Speaker: npc.Name, Text: node.Text, Options: options}
	}
	for {
		var msg ClientMessage
		if err := conn.ReadJSON(&msg); err != nil {
			return
		}
		switch msg.Type {
		case "input":
			s.Game.Input(playerID, sessionID, msg.X, msg.Z, msg.Run)
		case "party_invite":
			if err := s.Game.Invite(playerID, msg.ID); err != nil && !send(ErrorMessage{Type: "error", Message: err.Error()}) {
				return
			}
		case "party_accept":
			if err := s.Game.AcceptInvite(playerID, msg.PartyID); err != nil && !send(ErrorMessage{Type: "error", Message: err.Error()}) {
				return
			}
		case "party_decline":
			if err := s.Game.DeclineInvite(playerID, msg.PartyID); err != nil && !send(ErrorMessage{Type: "error", Message: err.Error()}) {
				return
			}
		case "start_quest":
			if err := s.Game.StartQuest(playerID, msg.DefinitionID); err != nil && !send(ErrorMessage{Type: "error", Message: err.Error()}) {
				return
			}
		case "quest_choice":
			if msg.Choice == nil || msg.NodeID == "" {
				if !send(ErrorMessage{Type: "error", Message: "node_id and choice are required"}) {
					return
				}
				continue
			}
			if err := s.Game.ChooseQuest(playerID, msg.QuestID, msg.NodeID, *msg.Choice); err != nil && !send(ErrorMessage{Type: "error", Message: err.Error()}) {
				return
			}
		case "create_character":
			if s.Characters == nil {
				if !send(ErrorMessage{Type: "error", Message: "character storage is unavailable"}) {
					return
				}
				continue
			}
			value := character.Character{
				ID:      playerID,
				Name:    strings.TrimSpace(msg.Name),
				Gender:  msg.Gender,
				AgeBand: msg.AgeBand,
				Career:  msg.Career,
			}
			if err := s.Characters.Create(r.Context(), value); err != nil {
				if !send(ErrorMessage{Type: "error", Message: err.Error()}) {
					return
				}
				continue
			}
			s.Game.SetCharacterProfile(playerID, game.CharacterProfile{Career: value.Career, AgeBand: value.AgeBand})
			if !send(CharacterMessage{Type: "character_created", Character: value}) {
				return
			}
		case "chunk":
			// Restrict coordinates to avoid overflow and unbounded numeric inputs.
			const maxChunkCoordinate = 1_000_000
			if msg.CX < -maxChunkCoordinate || msg.CX > maxChunkCoordinate || msg.CZ < -maxChunkCoordinate || msg.CZ > maxChunkCoordinate {
				return
			}
			if !s.Game.InAreaOfInterest(playerID, msg.CX, msg.CZ) {
				continue
			}
			chunk := ChunkMessage{Type: "chunk", CX: msg.CX, CZ: msg.CZ, Heights: s.Chunks.Get(msg.CX, msg.CZ)}
			// A client that cannot consume its chunk responses is disconnected.
			if !send(chunk) {
				return
			}
		case "interact":
			if node, ok := s.Game.Interact(playerID, msg.ID); ok && !send(dialogue(node)) {
				return
			}
		case "choose":
			if msg.Opt == nil {
				continue
			}
			node, ended, ok := s.Game.Choose(playerID, *msg.Opt)
			if !ok {
				continue
			}
			if ended {
				if !send(DialogueEndMessage{Type: "dialogue_end"}) {
					return
				}
			} else if !send(dialogue(node)) {
				return
			}
		}
	}
}
