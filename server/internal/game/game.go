// Package game owns player state and advances it at a fixed rate.
package game

import (
	"context"
	"math"
	"sync"
	"time"

	"github.com/kmanning-CA/hack-day-open-world/server/internal/npc"
)

const TickInterval = 50 * time.Millisecond
const Speed = 4.5 // world units per second while walking
const RunSpeed = 7.0 // world units per second while running

type Entity struct {
	ID   string  `json:"id"`
	Kind string  `json:"kind"`
	X    float64 `json:"x"`
	Z    float64 `json:"z"`
}

type player struct {
	entity       Entity
	x, z         float64
	running      bool
	snapshots    chan<- []Entity
	conversation npc.Conversation
}

// Game protects player state with a mutex; its tick never waits for a client.
type Game struct {
	mu      sync.Mutex
	players map[string]*player
}

func New() *Game { return &Game{players: make(map[string]*player)} }

func (g *Game) Join(id string, snapshots chan<- []Entity) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.players[id] = &player{entity: Entity{ID: id, Kind: "player"}, snapshots: snapshots}
}

func (g *Game) Leave(id string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.players, id)
}

// Interact starts a conversation only when the player is close to the NPC.
func (g *Game) Interact(playerID, targetID string) (npc.Node, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	p := g.players[playerID]
	if p == nil || targetID != npc.ID || math.Hypot(p.entity.X-npc.X, p.entity.Z-npc.Z) > npc.InteractionRange {
		return npc.Node{}, false
	}
	return p.conversation.Start(), true
}

// Choose checks distance again so moving away ends an active conversation.
func (g *Game) Choose(playerID string, option int) (npc.Node, bool, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	p := g.players[playerID]
	if p == nil {
		return npc.Node{}, false, false
	}
	if math.Hypot(p.entity.X-npc.X, p.entity.Z-npc.Z) > npc.InteractionRange {
		_, _, active := p.conversation.Choose(-1)
		p.conversation.End()
		return npc.Node{}, active, active
	}
	return p.conversation.Choose(option)
}

// Input sets a direction; its magnitude is limited to one.
func (g *Game) Input(id string, x, z float64, running bool) {
	if math.IsNaN(x) || math.IsNaN(z) || math.IsInf(x, 0) || math.IsInf(z, 0) {
		return
	}
	length := math.Hypot(x, z)
	if length > 1 {
		x /= length
		z /= length
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if p := g.players[id]; p != nil {
		p.x, p.z = x, z
		p.running = running
	}
}

func (g *Game) tick() {
	g.mu.Lock()
	defer g.mu.Unlock()
	entities := make([]Entity, 0, len(g.players)+1)
	entities = append(entities, Entity{ID: npc.ID, Kind: "npc", X: npc.X, Z: npc.Z})
	for _, p := range g.players {
		speed := Speed
		if p.running {
			speed = RunSpeed
		}
		p.entity.X += p.x * speed * TickInterval.Seconds()
		p.entity.Z += p.z * speed * TickInterval.Seconds()
		entities = append(entities, p.entity)
	}
	for _, p := range g.players {
		select {
		case p.snapshots <- entities:
		default:
		}
	}
}

// Run stops its ticker when ctx is cancelled.
func (g *Game) Run(ctx context.Context) {
	ticker := time.NewTicker(TickInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			g.tick()
		}
	}
}
