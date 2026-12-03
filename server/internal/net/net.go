// Package net implements the game's WebSocket protocol.
package net

import (
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net/http"
	"time"

	"github.com/gorilla/websocket"
	"github.com/kmanning-CA/hack-day-open-world/server/internal/game"
	"github.com/kmanning-CA/hack-day-open-world/server/internal/world"
)

type ClientMessage struct {
	Type string  `json:"t"`
	X    float64 `json:"x,omitempty"`
	Z    float64 `json:"z,omitempty"`
	CX   int64   `json:"cx,omitempty"`
	CZ   int64   `json:"cz,omitempty"`
	ID   string  `json:"id,omitempty"`
	Opt  int     `json:"opt,omitempty"`
}
type ChunkMessage struct {
	Type    string      `json:"t"`
	CX      int64       `json:"cx"`
	CZ      int64       `json:"cz"`
	Heights world.Chunk `json:"h"`
}
type WelcomeMessage struct {
	Type  string       `json:"t"`
	ID    string       `json:"id"`
	Chunk ChunkMessage `json:"chunk"`
}
type SnapshotMessage struct {
	Type     string        `json:"t"`
	Entities []game.Entity `json:"ents"`
}
type DialogueMessage struct {
	Type    string   `json:"t"`
	Speaker string   `json:"speaker"`
	Text    string   `json:"text"`
	Options []string `json:"opts"`
}
type DialogueEndMessage struct {
	Type string `json:"t"`
}

// Server handles WebSocket connections, with one reader and one writer each.
type Server struct {
	Seed   int64
	Logger *slog.Logger
	Game   *game.Game
}

var upgrader = websocket.Upgrader{} // Default origin check permits same-origin browsers.

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(4096)
	var hello ClientMessage
	if err := conn.ReadJSON(&hello); err != nil || hello.Type != "hello" {
		return
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		if s.Logger != nil {
			s.Logger.Error("generate player ID", "error", err)
		}
		return
	}
	if s.Game == nil {
		if s.Logger != nil {
			s.Logger.Error("game is not configured")
		}
		return
	}
	playerID := hex.EncodeToString(id[:])
	snapshots := make(chan []game.Entity, 1)
	stop := make(chan struct{})
	writerDone := make(chan struct{})
	ready := make(chan struct{})
	welcome := WelcomeMessage{Type: "welcome", ID: playerID, Chunk: ChunkMessage{Type: "chunk", Heights: world.GenChunk(s.Seed, 0, 0)}}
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
		for {
			select {
			case <-stop:
				return
			case entities := <-snapshots:
				if err := write(SnapshotMessage{Type: "snap", Entities: entities}); err != nil {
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
	s.Game.Join(playerID, snapshots)
	defer s.Game.Leave(playerID)
	for {
		var msg ClientMessage
		if err := conn.ReadJSON(&msg); err != nil {
			return
		}
		if msg.Type == "input" {
			s.Game.Input(playerID, msg.X, msg.Z)
		}
	}
}
