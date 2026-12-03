// Package game owns player state and advances it at a fixed rate.
package game

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/kmanning-CA/hack-day-open-world/server/internal/npc"
	"github.com/kmanning-CA/hack-day-open-world/server/internal/quest"
	"github.com/kmanning-CA/hack-day-open-world/server/internal/world"
)

const TickInterval = 50 * time.Millisecond
const Speed = 4.5        // world units per second while walking
const RunSpeed = 7.0     // world units per second while running
const AOIChunkRadius = 1 // Stream the player's chunk and its eight neighbors.
const inputQueueCapacity = 4096
const maxInputsPerTick = 1024
const MaxQuestPartySize = 3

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

type CharacterProfile struct {
	Career  string
	AgeBand string
}

type PartyEvent struct {
	Type      string   `json:"type"`
	PartyID   string   `json:"party_id,omitempty"`
	From      string   `json:"from,omitempty"`
	Members   []string `json:"members,omitempty"`
	PendingID string   `json:"pending_id,omitempty"`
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
	events       chan<- any
	session      uint64
	partyID      string
	questID      string
	career       string
	ageBand      string
	inventory    map[string]int
	conversation npc.Conversation
}

type party struct {
	id       string
	leaderID string
	members  []string
	questID  string
}

type partyInvite struct {
	partyID string
	fromID  string
}

// Game protects player state with a mutex; its tick never waits for a client.
type Game struct {
	mu           sync.Mutex
	players      map[string]*player
	inputs       chan inputCommand
	nextSession  uint64
	nextParty    uint64
	nextQuest    uint64
	parties      map[string]*party
	invites      map[string]partyInvite
	quests       map[string]*quest.Instance
	questContent *quest.Content
}

func New() *Game {
	content, err := quest.LoadDefaultContent()
	if err != nil {
		panic(err)
	}
	return NewWithQuestContent(content)
}

func NewWithQuestContent(content *quest.Content) *Game {
	return &Game{
		players:      make(map[string]*player),
		inputs:       make(chan inputCommand, inputQueueCapacity),
		parties:      make(map[string]*party),
		invites:      make(map[string]partyInvite),
		quests:       make(map[string]*quest.Instance),
		questContent: content,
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
func (g *Game) JoinWithUpdates(id string, updates chan WorldUpdate, events chan<- any, profiles ...CharacterProfile) uint64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	session := g.newSessionLocked()
	joined := &player{entity: Entity{ID: id, Kind: "player"}, updates: updates, events: events, session: session, inventory: make(map[string]int)}
	if len(profiles) > 0 {
		joined.career = profiles[0].Career
		joined.ageBand = profiles[0].AgeBand
	}
	g.players[id] = joined
	return session
}

func (g *Game) SetCharacterProfile(id string, profile CharacterProfile) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if member := g.players[id]; member != nil {
		member.career = profile.Career
		member.ageBand = profile.AgeBand
	}
}

func (g *Game) newSessionLocked() uint64 {
	g.nextSession++
	return g.nextSession
}

func (g *Game) Leave(id string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.removePlayerLocked(id)
}

func (g *Game) LeaveSession(id string, session uint64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if p := g.players[id]; p != nil && p.session == session {
		g.removePlayerLocked(id)
	}
}

func (g *Game) removePlayerLocked(id string) {
	p := g.players[id]
	if p == nil {
		return
	}
	for targetID, invite := range g.invites {
		if targetID == id || invite.fromID == id {
			delete(g.invites, targetID)
			if targetID != id {
				g.emitLocked(targetID, PartyEvent{Type: "party_invite_cancelled", PartyID: invite.partyID})
			}
		}
	}
	if currentParty := g.parties[p.partyID]; currentParty != nil {
		if currentParty.questID != "" {
			if instance := g.quests[currentParty.questID]; instance != nil {
				instance.Cancel()
				delete(g.quests, currentParty.questID)
			}
			for _, memberID := range currentParty.members {
				if member := g.players[memberID]; member != nil {
					member.questID = ""
					if memberID != id {
						g.emitLocked(memberID, quest.Event{Type: "quest_cancelled", QuestID: currentParty.questID, Text: "A party member disconnected."})
					}
				}
			}
		}
		for _, memberID := range currentParty.members {
			if member := g.players[memberID]; member != nil && memberID != id {
				member.partyID = ""
				g.emitLocked(memberID, PartyEvent{Type: "party_disbanded", PartyID: currentParty.id})
			}
		}
		delete(g.parties, currentParty.id)
	}
	delete(g.players, id)
}

func (g *Game) Invite(playerID, targetID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	from, target := g.players[playerID], g.players[targetID]
	if from == nil || target == nil {
		return errors.New("both players must be connected")
	}
	if playerID == targetID {
		return errors.New("cannot invite yourself")
	}
	if from.questID != "" || target.questID != "" {
		return errors.New("players in a quest cannot change parties")
	}
	if target.partyID != "" {
		return errors.New("target is already in a party")
	}
	if _, exists := g.invites[targetID]; exists {
		return errors.New("target already has a pending party invite")
	}
	var currentParty *party
	newParty := from.partyID == ""
	if newParty {
		g.nextParty++
		partyID := fmt.Sprintf("party-%d", g.nextParty)
		currentParty = &party{id: partyID, leaderID: playerID, members: []string{playerID}}
	} else {
		currentParty = g.parties[from.partyID]
		if currentParty == nil || currentParty.leaderID != playerID {
			return errors.New("only the party leader can invite players")
		}
		if len(currentParty.members) >= MaxQuestPartySize {
			return errors.New("party is full")
		}
	}
	if from.partyID == "" {
		g.parties[currentParty.id] = currentParty
		from.partyID = currentParty.id
	}
	g.invites[targetID] = partyInvite{partyID: currentParty.id, fromID: playerID}
	if !g.emitLocked(targetID, PartyEvent{Type: "party_invite", PartyID: currentParty.id, From: playerID}) {
		delete(g.invites, targetID)
		if newParty {
			delete(g.parties, currentParty.id)
			from.partyID = ""
		}
		return errors.New("target event queue is full")
	}
	g.emitLocked(playerID, PartyEvent{Type: "party_update", PartyID: currentParty.id, Members: append([]string(nil), currentParty.members...), PendingID: targetID})
	return nil
}

func (g *Game) AcceptInvite(playerID, partyID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	member := g.players[playerID]
	if member == nil {
		return errors.New("player is not connected")
	}
	if member.partyID != "" || member.questID != "" {
		return errors.New("player is already in a party or quest")
	}
	invite, exists := g.invites[playerID]
	if !exists || invite.partyID != partyID {
		return errors.New("party invite not found")
	}
	currentParty := g.parties[partyID]
	if currentParty == nil || currentParty.questID != "" || len(currentParty.members) >= MaxQuestPartySize {
		delete(g.invites, playerID)
		return errors.New("party is no longer available")
	}
	currentParty.members = append(currentParty.members, playerID)
	member.partyID = partyID
	delete(g.invites, playerID)
	if len(currentParty.members) == MaxQuestPartySize {
		for targetID, pending := range g.invites {
			if pending.partyID == partyID {
				delete(g.invites, targetID)
				g.emitLocked(targetID, PartyEvent{Type: "party_invite_cancelled", PartyID: partyID})
			}
		}
	}
	update := PartyEvent{Type: "party_update", PartyID: partyID, Members: append([]string(nil), currentParty.members...)}
	for _, id := range currentParty.members {
		g.emitLocked(id, update)
	}
	return nil
}

func (g *Game) DeclineInvite(playerID, partyID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	invite, exists := g.invites[playerID]
	if !exists || invite.partyID != partyID {
		return errors.New("party invite not found")
	}
	delete(g.invites, playerID)
	g.emitLocked(invite.fromID, PartyEvent{Type: "party_invite_declined", PartyID: partyID, From: playerID})
	currentParty := g.parties[partyID]
	if currentParty != nil && len(currentParty.members) == 1 {
		stillInviting := false
		for _, pending := range g.invites {
			if pending.partyID == partyID {
				stillInviting = true
				break
			}
		}
		if !stillInviting {
			if leader := g.players[currentParty.leaderID]; leader != nil {
				leader.partyID = ""
			}
			delete(g.parties, partyID)
		}
	}
	return nil
}

func (g *Game) StartQuest(playerID, definitionID string) error {
	g.mu.Lock()
	currentPlayer := g.players[playerID]
	if currentPlayer == nil {
		g.mu.Unlock()
		return errors.New("player is not connected")
	}
	if currentPlayer.questID != "" {
		g.mu.Unlock()
		return errors.New("player already has an active quest")
	}
	if _, hasInvite := g.invites[playerID]; hasInvite && currentPlayer.partyID == "" {
		g.mu.Unlock()
		return errors.New("accept or decline the pending party invite first")
	}
	if currentPlayer.partyID == "" {
		g.nextParty++
		partyID := fmt.Sprintf("party-%d", g.nextParty)
		currentPlayer.partyID = partyID
		g.parties[partyID] = &party{id: partyID, leaderID: playerID, members: []string{playerID}}
	}
	currentParty := g.parties[currentPlayer.partyID]
	if currentParty == nil || currentParty.leaderID != playerID {
		g.mu.Unlock()
		return errors.New("only the party leader can start a quest")
	}
	if len(currentParty.members) < 1 || len(currentParty.members) > MaxQuestPartySize {
		g.mu.Unlock()
		return errors.New("quest party must contain one to three players")
	}
	if currentParty.questID != "" {
		g.mu.Unlock()
		return errors.New("party already has an active quest")
	}
	if g.questContent == nil {
		g.mu.Unlock()
		return errors.New("quest content is unavailable")
	}
	if definitionID == "" {
		definitionID = g.questContent.DefaultQuest
	}
	definition, exists := g.questContent.Quests[definitionID]
	if !exists {
		g.mu.Unlock()
		return errors.New("quest definition not found")
	}
	members := make([]quest.Member, 0, len(currentParty.members))
	for _, memberID := range currentParty.members {
		member := g.players[memberID]
		if member == nil || member.events == nil || member.questID != "" {
			g.mu.Unlock()
			return errors.New("all party members must be connected and available")
		}
		members = append(members, quest.Member{
			ID:     memberID,
			Leader: memberID == currentParty.leaderID,
			State:  quest.PlayerState{Career: member.career, AgeBand: member.ageBand, Inventory: member.inventory},
			Output: member.events,
		})
	}
	g.nextQuest++
	questID := fmt.Sprintf("quest-%d", g.nextQuest)
	instance, err := quest.NewInstance(questID, definition, g.questContent.LootTables, members, g.finishQuest)
	if err != nil {
		g.mu.Unlock()
		return err
	}
	g.quests[questID] = instance
	currentParty.questID = questID
	for targetID, invite := range g.invites {
		if invite.partyID == currentParty.id {
			delete(g.invites, targetID)
			g.emitLocked(targetID, PartyEvent{Type: "party_invite_cancelled", PartyID: currentParty.id})
		}
	}
	for _, memberID := range currentParty.members {
		g.players[memberID].questID = questID
	}
	instance.Start()
	g.mu.Unlock()
	return nil
}

func (g *Game) ChooseQuest(playerID, questID, nodeID string, choice int) error {
	g.mu.Lock()
	member := g.players[playerID]
	if member == nil || member.questID != questID {
		g.mu.Unlock()
		return errors.New("quest is not active for this player")
	}
	instance := g.quests[questID]
	g.mu.Unlock()
	if instance == nil {
		return errors.New("quest is no longer active")
	}
	return instance.Choose(quest.ChoiceCommand{PlayerID: playerID, NodeID: nodeID, Choice: choice})
}

func (g *Game) finishQuest(questID string, rewards map[string]quest.LootItem) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.quests, questID)
	for _, member := range g.players {
		if member.questID == questID {
			member.questID = ""
			if reward, awarded := rewards[member.entity.ID]; awarded {
				member.inventory[reward.ID] += reward.Amount
			}
			if currentParty := g.parties[member.partyID]; currentParty != nil && currentParty.questID == questID {
				currentParty.questID = ""
			}
		}
	}
}

func (g *Game) emitLocked(playerID string, event any) bool {
	member := g.players[playerID]
	if member == nil || member.events == nil {
		return false
	}
	select {
	case member.events <- event:
		return true
	default:
		return false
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
