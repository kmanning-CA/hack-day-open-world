// Package npc contains the world's dialogue tree and conversation state.
package npc

const ID = "wanderer"
const Name = "The Wanderer"
const X = 2.0
const Z = 0.0
const InteractionRange = 3.0

type Option struct {
	Text string
	Next string
}
type Node struct {
	Text    string
	Options []Option
}

var dialogue = map[string]Node{
	"start":    {Text: "A new traveler! What brings you here?", Options: []Option{{Text: "Tell me about this place.", Next: "world"}, {Text: "Who are you?", Next: "wanderer"}, {Text: "Goodbye.", Next: ""}}},
	"world":    {Text: "The hills keep changing, but the stars always lead me home.", Options: []Option{{Text: "Tell me about yourself.", Next: "wanderer"}, {Text: "Goodbye.", Next: ""}}},
	"wanderer": {Text: "Just a wanderer collecting stories. Perhaps we'll make one together.", Options: []Option{{Text: "Tell me about this place.", Next: "world"}, {Text: "Goodbye.", Next: ""}}},
}

// Conversation is owned by one player. Its zero value is inactive.
type Conversation struct{ current string }

func (c *Conversation) Start() Node { c.current = "start"; return dialogue[c.current] }
func (c *Conversation) End()        { c.current = "" }

// Choose returns the current node after an invalid choice; ended is true only
// when an active conversation ends. ok is false when no conversation exists.
func (c *Conversation) Choose(index int) (node Node, ended, ok bool) {
	node, ok = dialogue[c.current]
	if !ok {
		return Node{}, false, false
	}
	if index < 0 || index >= len(node.Options) {
		return node, false, true
	}
	next := node.Options[index].Next
	if next == "" {
		c.End()
		return Node{}, true, true
	}
	c.current = next
	return dialogue[next], false, true
}
