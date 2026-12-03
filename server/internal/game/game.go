// Package game owns player state and advances it at a fixed rate.
package game

import (
	"context"
	"math"
	"sync"
	"time"

	"github.com/kmanning-CA/hack-day-open-world/server/internal/npc"
	"github.com/kmanning-CA/hack-day-open-world/server/internal/world"
)

const TickInterval = 50 * time.Millisecond
const Speed = 4.5        // world units per second while walking
const RunSpeed = 7.0     // world units per second while running
const AOIChunkRadius = 1 // Stream the player's chunk and its eight neighbors.
const inputQueueCapacity = 4096
const maxInputsPerTick = 1024

type Entity struct {
	ID   string  `json:"id"`
	Kind string  `json:"kind"`
	X    float64 `json:"x"`
	Z    float64 `json:"z"`
}

// ChunkCoord identifies a terrain chunk in the player's area of interest.
type ChunkCoord struct {
	X int64 `json:"x"`
	Z int64 `json:"z"`
}

// WorldUpdate is the authoritative view for one player at a tick.
type WorldUpdate struct {
	Entities []Entity
	Chunks   []ChunkCoord
}

type inputCommand struct {
	playerID string
	session  uint64
	x, z     float64
	running  bool
}

type player struct {
	entity       Entity
	x, z         float64
	running      bool
	snapshots    chan<- []Entity
	updates      chan WorldUpdate
	session      uint64
	conversation npc.Conversation
}

// Game protects player state with a mutex; its tick never waits for a client.
type Game struct {
	mu          sync.Mutex
	players     map[string]*player
	inputs      chan inputCommand
	nextSession uint64
}

func New() *Game {
	return &Game{
		players: make(map[string]*player),
		inputs:  make(chan inputCommand, inputQueueCapacity),
	}
}

func (g *Game) Join(id string, snapshots chan<- []Entity) uint64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	session := g.newSessionLocked()
	g.players[id] = &player{entity: Entity{ID: id, Kind: "player"}, snapshots: snapshots, session: session}
	return session
}

// JoinWithUpdates subscribes a connection to its filtered world view.
func (g *Game) JoinWithUpdates(id string, updates chan WorldUpdate) uint64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	session := g.newSessionLocked()
	g.players[id] = &player{entity: Entity{ID: id, Kind: "player"}, updates: updates, session: session}
	return session
}

func (g *Game) newSessionLocked() uint64 {
	g.nextSession++
	return g.nextSession
}

func (g *Game) Leave(id string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.players, id)
}

func (g *Game) LeaveSession(id string, session uint64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if p := g.players[id]; p != nil && p.session == session {
		delete(g.players, id)
	}
}

// InAreaOfInterest reports whether a chunk is inside the player's streamed view.
func (g *Game) InAreaOfInterest(id string, cx, cz int64) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	p := g.players[id]
	if p == nil {
		return false
	}
	for _, coord := range nearbyChunks(p.entity.X, p.entity.Z) {
		if coord.X == cx && coord.Z == cz {
			return true
		}
	}
	return false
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

// Input queues a direction for the next tick; its magnitude is limited to one.
func (g *Game) Input(id string, session uint64, x, z float64, running bool) {
	if math.IsNaN(x) || math.IsNaN(z) || math.IsInf(x, 0) || math.IsInf(z, 0) {
		return
	}
	length := math.Hypot(x, z)
	if length > 1 {
		x /= length
		z /= length
	}
	command := inputCommand{playerID: id, session: session, x: x, z: z, running: running}
	select {
	case g.inputs <- command:
	default:
		// Replace an old queued input rather than blocking a connection reader.
		select {
		case <-g.inputs:
		default:
		}
		select {
		case g.inputs <- command:
		default:
		}
	}
}

func (g *Game) tick() {
	g.mu.Lock()
	defer g.mu.Unlock()
	inputsDrained := false
	for processed := 0; processed < maxInputsPerTick && !inputsDrained; {
		select {
		case command := <-g.inputs:
			processed++
			if p := g.players[command.playerID]; p != nil && p.session == command.session {
				p.x, p.z = command.x, command.z
				p.running = command.running
			}
		default:
			inputsDrained = true
		}
	}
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
		coords := nearbyChunks(p.entity.X, p.entity.Z)
		visible := make([]Entity, 0, len(entities))
		for _, entity := range entities {
			if inChunkArea(entity.X, entity.Z, coords) {
				visible = append(visible, entity)
			}
		}
		if p.updates != nil {
			update := WorldUpdate{Entities: visible, Chunks: coords}
			select {
			case p.updates <- update:
			default:
				// Keep only the newest view if a client falls behind.
				select {
				case <-p.updates:
				default:
				}
				select {
				case p.updates <- update:
				default:
				}
			}
		}
		if p.snapshots != nil {
			select {
			case p.snapshots <- visible:
			default:
			}
		}
	}
}

func nearbyChunks(x, z float64) []ChunkCoord {
	cx := int64(math.Floor(x / world.ChunkSize))
	cz := int64(math.Floor(z / world.ChunkSize))
	coords := make([]ChunkCoord, 0, (AOIChunkRadius*2+1)*(AOIChunkRadius*2+1))
	for dz := -AOIChunkRadius; dz <= AOIChunkRadius; dz++ {
		for dx := -AOIChunkRadius; dx <= AOIChunkRadius; dx++ {
			coords = append(coords, ChunkCoord{X: cx + int64(dx), Z: cz + int64(dz)})
		}
	}
	return coords
}

func inChunkArea(x, z float64, coords []ChunkCoord) bool {
	cx := int64(math.Floor(x / world.ChunkSize))
	cz := int64(math.Floor(z / world.ChunkSize))
	for _, coord := range coords {
		if coord.X == cx && coord.Z == cz {
			return true
		}
	}
	return false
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
