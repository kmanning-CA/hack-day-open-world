// Package quest runs isolated, server-owned quest instances.
package quest

import (
	"errors"
	"sync"
	"sync/atomic"
)

var (
	ErrNotMember       = errors.New("player is not in this quest")
	ErrFinished        = errors.New("quest is already finished")
	ErrBusy            = errors.New("quest is not accepting choices")
	ErrInvalidChoice   = errors.New("choice is not available")
	ErrChoiceSubmitted = errors.New("a choice has already been submitted")
)

type Event struct {
	Type    string   `json:"type"`
	QuestID string   `json:"quest_id"`
	NodeID  string   `json:"node_id,omitempty"`
	Prompt  string   `json:"prompt,omitempty"`
	Choices []string `json:"choices,omitempty"`
	Outcome string   `json:"outcome,omitempty"`
	Text    string   `json:"text,omitempty"`
}

type ChoiceCommand struct {
	PlayerID string
	Choice   int
}

type Instance struct {
	id              string
	members         map[string]chan<- any
	commands        chan ChoiceCommand
	stop            chan struct{}
	stopOnce        sync.Once
	started         atomic.Bool
	finished        atomic.Bool
	choiceSubmitted atomic.Bool
	onDone          func(string)
}

// Nodes defines the M3 bridge quest: one decision and two terminal outcomes.
var nodes = map[string]node{
	"bridge": {
		prompt: "The village bridge has collapsed. How should the party help?",
		choices: []choice{
			{text: "Organize villagers to repair it", next: "bridge_repaired"},
			{text: "Build a temporary ferry", next: "ferry_built"},
		},
	},
	"bridge_repaired": {outcome: "bridge_repaired", text: "The bridge is repaired, and the village road is open again."},
	"ferry_built":     {outcome: "ferry_built", text: "The ferry carries villagers safely across the river."},
}

type choice struct {
	text string
	next string
}

type node struct {
	prompt  string
	choices []choice
	outcome string
	text    string
}

func NewInstance(id string, members map[string]chan<- any, onDone func(string)) *Instance {
	outputs := make(map[string]chan<- any, len(members))
	for playerID, output := range members {
		outputs[playerID] = output
	}
	return &Instance{
		id:       id,
		members:  outputs,
		commands: make(chan ChoiceCommand, 8),
		stop:     make(chan struct{}),
		onDone:   onDone,
	}
}

func (i *Instance) Start() {
	if i.started.CompareAndSwap(false, true) {
		go i.run()
	}
}

func (i *Instance) Choose(command ChoiceCommand) error {
	if _, exists := i.members[command.PlayerID]; !exists {
		return ErrNotMember
	}
	if i.finished.Load() {
		return ErrFinished
	}
	if command.Choice < 0 || command.Choice >= len(nodes["bridge"].choices) {
		return ErrInvalidChoice
	}
	if !i.choiceSubmitted.CompareAndSwap(false, true) {
		return ErrChoiceSubmitted
	}
	select {
	case i.commands <- command:
		return nil
	case <-i.stop:
		i.choiceSubmitted.Store(false)
		return ErrFinished
	default:
		i.choiceSubmitted.Store(false)
		return ErrBusy
	}
}

func (i *Instance) Cancel() {
	i.stopOnce.Do(func() { close(i.stop) })
}

func (i *Instance) run() {
	nodeID := "bridge"
	i.publishNode(nodeID)
	for {
		select {
		case <-i.stop:
			return
		case command := <-i.commands:
			current := nodes[nodeID]
			if command.Choice < 0 || command.Choice >= len(current.choices) {
				continue
			}
			nodeID = current.choices[command.Choice].next
			next := nodes[nodeID]
			if next.outcome == "" {
				i.publishNode(nodeID)
				continue
			}
			i.finished.Store(true)
			i.broadcast(Event{Type: "quest_result", QuestID: i.id, Outcome: next.outcome, Text: next.text})
			if i.onDone != nil {
				i.onDone(i.id)
			}
			return
		}
	}
}

func (i *Instance) publishNode(nodeID string) {
	current := nodes[nodeID]
	choices := make([]string, len(current.choices))
	for index, option := range current.choices {
		choices[index] = option.text
	}
	i.broadcast(Event{Type: "quest_node", QuestID: i.id, NodeID: nodeID, Prompt: current.prompt, Choices: choices})
}

func (i *Instance) broadcast(event Event) {
	for _, output := range i.members {
		select {
		case output <- event:
		case <-i.stop:
			return
		}
	}
}
