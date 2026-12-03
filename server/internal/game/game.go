// Package game owns player state and advances it at a fixed rate.
package game

import (
	"context"
	"math"
	"sync"
	"time"
)

const TickInterval = 50 * time.Millisecond
const Speed = 4.0 // world units per second

type Entity struct {
	ID string  `json:"id"`
	X  float64 `json:"x"`
	Z  float64 `json:"z"`
}

type player struct {
	entity    Entity
	x, z      float64
	snapshots chan<- []Entity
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
	g.players[id] = &player{entity: Entity{ID: id}, snapshots: snapshots}
}

func (g *Game) Leave(id string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.players, id)
}

// Input sets a direction; its magnitude is limited to one.
func (g *Game) Input(id string, x, z float64) {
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
	}
}

func (g *Game) tick() {
	g.mu.Lock()
	defer g.mu.Unlock()
	entities := make([]Entity, 0, len(g.players))
	for _, p := range g.players {
		p.entity.X += p.x * Speed * TickInterval.Seconds()
		p.entity.Z += p.z * Speed * TickInterval.Seconds()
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
