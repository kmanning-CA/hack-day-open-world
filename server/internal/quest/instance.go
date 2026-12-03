// Package quest runs isolated, server-owned quest instances.
package quest

import (
	"crypto/rand"
	"errors"
	"math/big"
	"sync"
	"sync/atomic"
)

var (
	ErrNotMember     = errors.New("player is not in this quest")
	ErrFinished      = errors.New("quest is already finished")
	ErrBusy          = errors.New("quest is not accepting choices")
	ErrInvalidChoice = errors.New("choice is not available")
	ErrAlreadyVoted  = errors.New("player has already voted at this node")
	ErrStaleChoice   = errors.New("choice is for a different quest node")
)

type LootItem struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category"`
	Amount   int    `json:"amount"`
}

type PlayerState struct {
	Career    string
	AgeBand   string
	Inventory map[string]int
}

type Member struct {
	ID     string
	Leader bool
	State  PlayerState
	Output chan<- any
}

type Event struct {
	Type          string     `json:"type"`
	QuestID       string     `json:"quest_id"`
	DefinitionID  string     `json:"definition_id,omitempty"`
	NodeID        string     `json:"node_id,omitempty"`
	Prompt        string     `json:"prompt,omitempty"`
	Choices       []string   `json:"choices,omitempty"`
	Available     []bool     `json:"available,omitempty"`
	Outcome       string     `json:"outcome,omitempty"`
	Text          string     `json:"text,omitempty"`
	LootCategory  string     `json:"loot_category,omitempty"`
	Loot          []LootItem `json:"loot,omitempty"`
	VotesReceived int        `json:"votes_received,omitempty"`
	PartySize     int        `json:"party_size,omitempty"`
}

type ChoiceCommand struct {
	PlayerID string
	NodeID   string
	Choice   int
	response chan error
}

type Instance struct {
	id         string
	definition Definition
	lootTables map[string]LootTable
	members    map[string]Member
	memberIDs  []string
	leaderID   string
	commands   chan ChoiceCommand
	stop       chan struct{}
	done       chan struct{}
	stopOnce   sync.Once
	started    atomic.Bool
	finished   atomic.Bool
	onDone     func(string, map[string]LootItem)
}

func NewInstance(id string, definition Definition, lootTables map[string]LootTable, members []Member, onDone func(string, map[string]LootItem)) (*Instance, error) {
	if len(members) < 1 || len(members) > 3 {
		return nil, errors.New("quest party must contain one to three members")
	}
	outputs := make(map[string]Member, len(members))
	memberIDs := make([]string, 0, len(members))
	leaderID := ""
	leaders := 0
	for _, member := range members {
		if member.ID == "" || member.Output == nil {
			return nil, errors.New("quest members require an ID and event queue")
		}
		if _, exists := outputs[member.ID]; exists {
			return nil, errors.New("quest member IDs must be unique")
		}
		if member.Leader {
			leaders++
			leaderID = member.ID
		}
		member.State.Inventory = cloneInventory(member.State.Inventory)
		outputs[member.ID] = member
		memberIDs = append(memberIDs, member.ID)
	}
	if leaders != 1 {
		return nil, errors.New("quest party must have exactly one leader")
	}
	return &Instance{
		id: id, definition: definition, lootTables: lootTables,
		members: outputs, memberIDs: memberIDs, leaderID: leaderID, commands: make(chan ChoiceCommand, len(members)),
		stop: make(chan struct{}), done: make(chan struct{}), onDone: onDone,
	}, nil
}

func cloneInventory(inventory map[string]int) map[string]int {
	cloned := make(map[string]int, len(inventory))
	for id, amount := range inventory {
		cloned[id] = amount
	}
	return cloned
}

func (i *Instance) Start() {
	if i.started.CompareAndSwap(false, true) {
		go i.run()
	}
}

func (i *Instance) Choose(command ChoiceCommand) error {
	if !i.started.Load() {
		return ErrBusy
	}
	if _, exists := i.members[command.PlayerID]; !exists {
		return ErrNotMember
	}
	if i.finished.Load() {
		return ErrFinished
	}
	command.response = make(chan error, 1)
	select {
	case i.commands <- command:
	case <-i.stop:
		return ErrFinished
	case <-i.done:
		return ErrFinished
	default:
		return ErrBusy
	}
	select {
	case err := <-command.response:
		return err
	case <-i.stop:
		return ErrFinished
	case <-i.done:
		select {
		case err := <-command.response:
			return err
		default:
			return ErrFinished
		}
	}
}

func (i *Instance) Cancel() {
	i.stopOnce.Do(func() { close(i.stop) })
}

func (i *Instance) run() {
	defer close(i.done)
	nodeID := i.definition.StartNode
	votes := make(map[string]int, len(i.members))
	i.publishNode(nodeID)
	for {
		select {
		case <-i.stop:
			return
		case command := <-i.commands:
			if command.NodeID != nodeID {
				command.response <- ErrStaleChoice
				continue
			}
			if _, alreadyVoted := votes[command.PlayerID]; alreadyVoted {
				command.response <- ErrAlreadyVoted
				continue
			}
			current := i.definition.Nodes[nodeID]
			if command.Choice < 0 || command.Choice >= len(current.Choices) {
				command.response <- ErrInvalidChoice
				continue
			}
			member := i.members[command.PlayerID]
			if !available(current.Choices[command.Choice].Requires, member.State) {
				command.response <- ErrInvalidChoice
				continue
			}
			votes[command.PlayerID] = command.Choice
			command.response <- nil
			i.broadcast(Event{Type: "quest_vote_progress", QuestID: i.id, DefinitionID: i.definition.ID, VotesReceived: len(votes), PartySize: len(i.members)})
			if len(votes) != len(i.members) {
				continue
			}
			selected := resolveVote(votes, current, i.leaderID)
			nodeID = current.Choices[selected].Next
			next := i.definition.Nodes[nodeID]
			clear(votes)
			if next.LootCategory != "" {
				i.complete(next)
				return
			}
			i.publishNode(nodeID)
		}
	}
}

func resolveVote(votes map[string]int, node Node, leaderID string) int {
	counts := make([]int, len(node.Choices))
	for _, choice := range votes {
		counts[choice]++
	}
	maxVotes := 0
	for _, count := range counts {
		if count > maxVotes {
			maxVotes = count
		}
	}
	var tied []int
	for choice, count := range counts {
		if count == maxVotes {
			tied = append(tied, choice)
		}
	}
	if len(tied) == 1 {
		return tied[0]
	}
	if leaderChoice, voted := votes[leaderID]; voted {
		for _, candidate := range tied {
			if candidate == leaderChoice {
				return leaderChoice
			}
		}
	}
	return tied[0]
}

func (i *Instance) publishNode(nodeID string) {
	current := i.definition.Nodes[nodeID]
	for _, memberID := range i.memberIDs {
		member := i.members[memberID]
		choices := make([]string, len(current.Choices))
		availableChoices := make([]bool, len(current.Choices))
		for index, option := range current.Choices {
			choices[index] = option.Text
			availableChoices[index] = available(option.Requires, member.State)
		}
		i.send(member, Event{Type: "quest_node", QuestID: i.id, DefinitionID: i.definition.ID, NodeID: nodeID, Prompt: current.Prompt, Choices: choices, Available: availableChoices, PartySize: len(i.members)})
	}
}

func (i *Instance) complete(terminal Node) {
	table := i.lootTables[terminal.LootCategory]
	items := make([]LootItem, len(i.memberIDs))
	for index := range items {
		item, err := rollItem(table)
		if err != nil {
			i.finished.Store(true)
			i.broadcast(Event{Type: "quest_error", QuestID: i.id, Text: "Quest loot could not be generated."})
			if i.onDone != nil {
				i.onDone(i.id, nil)
			}
			return
		}
		items[index] = item
	}
	if err := shuffle(items); err != nil {
		i.finished.Store(true)
		i.broadcast(Event{Type: "quest_error", QuestID: i.id, Text: "Quest loot could not be assigned."})
		if i.onDone != nil {
			i.onDone(i.id, nil)
		}
		return
	}
	rewards := make(map[string]LootItem, len(i.memberIDs))
	for index, memberID := range i.memberIDs {
		rewards[memberID] = items[index]
	}
	i.finished.Store(true)
	if i.onDone != nil {
		i.onDone(i.id, rewards)
	}
	for _, memberID := range i.memberIDs {
		item := rewards[memberID]
		i.send(i.members[memberID], Event{Type: "quest_result", QuestID: i.id, DefinitionID: i.definition.ID, Outcome: terminal.Outcome, Text: terminal.Text, LootCategory: terminal.LootCategory, Loot: []LootItem{item}})
	}
}

func rollItem(table LootTable) (LootItem, error) {
	totalWeight := int64(0)
	for _, item := range table.Items {
		totalWeight += int64(item.Weight)
	}
	selection, err := rand.Int(rand.Reader, big.NewInt(totalWeight))
	if err != nil {
		return LootItem{}, err
	}
	chosen := table.Items[len(table.Items)-1]
	roll := selection.Int64()
	for _, item := range table.Items {
		if roll < int64(item.Weight) {
			chosen = item
			break
		}
		roll -= int64(item.Weight)
	}
	amountRange := int64(chosen.MaxAmount - chosen.MinAmount + 1)
	amount, err := rand.Int(rand.Reader, big.NewInt(amountRange))
	if err != nil {
		return LootItem{}, err
	}
	return LootItem{ID: chosen.ID, Name: chosen.Name, Category: table.Category, Amount: chosen.MinAmount + int(amount.Int64())}, nil
}

func shuffle(items []LootItem) error {
	for index := len(items) - 1; index > 0; index-- {
		selected, err := rand.Int(rand.Reader, big.NewInt(int64(index+1)))
		if err != nil {
			return err
		}
		other := int(selected.Int64())
		items[index], items[other] = items[other], items[index]
	}
	return nil
}

func available(requirement Requirement, state PlayerState) bool {
	if requirement.Career != "" && requirement.Career != state.Career {
		return false
	}
	if requirement.AgeBand != "" && requirement.AgeBand != state.AgeBand {
		return false
	}
	if requirement.Item != "" && state.Inventory[requirement.Item] <= 0 {
		return false
	}
	return true
}

func (i *Instance) send(member Member, event Event) {
	select {
	case member.Output <- event:
	case <-i.stop:
	}
}

func (i *Instance) broadcast(event Event) {
	for _, memberID := range i.memberIDs {
		i.send(i.members[memberID], event)
	}
}
