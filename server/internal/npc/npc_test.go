package npc

import "testing"

func TestDialogueBranches(t *testing.T) {
	for _, tc := range []struct {
		name    string
		choices []int
		texts   []string
	}{
		{"world then goodbye", []int{0, 1}, []string{dialogue["world"].Text}},
		{"wanderer then goodbye", []int{1, 1}, []string{dialogue["wanderer"].Text}},
		{"world wanderer world goodbye", []int{0, 0, 0, 1}, []string{dialogue["world"].Text, dialogue["wanderer"].Text, dialogue["world"].Text}},
		{"immediate goodbye", []int{2}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var c Conversation
			if _, _, ok := c.Choose(0); ok {
				t.Fatal("choice before start accepted")
			}
			c.Start()
			for i, choice := range tc.choices {
				node, ended, ok := c.Choose(choice)
				if !ok || ended != (i == len(tc.choices)-1) {
					t.Fatalf("choice %d: ended=%v ok=%v", choice, ended, ok)
				}
				if !ended && node.Text != tc.texts[i] {
					t.Fatalf("unexpected node: %q", node.Text)
				}
			}
			if _, _, ok := c.Choose(0); ok {
				t.Fatal("choice after ending accepted")
			}
		})
	}
}

func TestInvalidChoiceKeepsCurrentNode(t *testing.T) {
	var c Conversation
	start := c.Start()
	for _, option := range []int{-1, 99} {
		node, ended, ok := c.Choose(option)
		if !ok || ended || node.Text != start.Text {
			t.Fatalf("invalid choice %d changed state", option)
		}
	}
	if node, ended, ok := c.Choose(1); !ok || ended || node.Text != dialogue["wanderer"].Text {
		t.Fatal("valid choice after invalid rejected")
	}
}
