// Package net implements the game's WebSocket protocol.
package net

import (
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net/http"
	"time"

	"github.com/gorilla/websocket"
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
type Entity struct {
	ID string  `json:"id"`
	X  float64 `json:"x"`
	Z  float64 `json:"z"`
}
type SnapshotMessage struct {
	Type     string   `json:"t"`
	Entities []Entity `json:"ents"`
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
}

var upgrader = websocket.Upgrader{} // Default origin check permits same-origin browsers.

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(4096)
	out := make(chan any, 8)
	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		for msg := range out {
			if err := conn.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
				conn.Close()
				return
			}
			if err := conn.WriteJSON(msg); err != nil {
				conn.Close()
				return
			}
		}
	}()
	defer func() { close(out); <-writerDone }()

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
	select {
	case out <- WelcomeMessage{Type: "welcome", ID: hex.EncodeToString(id[:]), Chunk: ChunkMessage{Type: "chunk", Heights: world.GenChunk(s.Seed, 0, 0)}}:
	case <-writerDone:
		return
	}
	// Future milestones handle the remaining message types here.
	for {
		var msg ClientMessage
		if err := conn.ReadJSON(&msg); err != nil {
			return
		}
	}
}
