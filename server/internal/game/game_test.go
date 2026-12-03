package game

import (
	"math"
	"testing"

	"github.com/kmanning-CA/hack-day-open-world/server/internal/npc"
)

func TestMovementAndSlowClient(t *testing.T) {
	g := New()
	fast := make(chan []Entity, 2)
	slow := make(chan []Entity, 1)
	fastSession := g.Join("fast", fast)
	g.Join("slow", slow)
	g.Input("fast", fastSession, 3, 4, false)
	g.tick()
	g.tick() // slow's full queue must not block the second tick.
	<-fast
	entities := <-fast
	found := false
	for _, e := range entities {
		if e.ID == "fast" {
			found = true
			if math.Abs(e.X-0.24) > 1e-9 || math.Abs(e.Z-0.32) > 1e-9 {
				t.Fatalf("unexpected position: %+v", e)
			}
		}
	}
	if !found {
		t.Fatal("moving player missing from snapshot")
	}
	g.Leave("slow")
	g.Input("fast", fastSession, 0, 0, false)
	g.tick()
	if got := <-fast; len(got) != 2 || got[0].ID != npc.ID || got[1].ID != "fast" {
		t.Fatalf("unexpected players: %+v", got)
	}
}

func TestDialogueDistanceAndPlayerState(t *testing.T) {
	g := New()
	aSession := g.Join("a", make(chan []Entity, 1))
	g.Join("b", make(chan []Entity, 1))
	if _, ok := g.Interact("a", "other"); ok {
		t.Fatal("unknown NPC accepted")
	}
	if _, ok := g.Interact("a", npc.ID); !ok {
		t.Fatal("nearby NPC rejected")
	}
	if _, _, ok := g.Choose("b", 0); ok {
		t.Fatal("another player inherited a conversation")
	}
	g.Input("a", aSession, -1, 0, false)
	for i := 0; i < 16; i++ {
		g.tick()
	}
	if _, ok := g.Interact("a", npc.ID); ok {
		t.Fatal("distant NPC accepted")
	}
	if _, ended, ok := g.Choose("a", 0); !ok || !ended {
		t.Fatal("walking away did not end conversation")
	}
	if _, _, ok := g.Choose("a", 0); ok {
		t.Fatal("conversation remained active")
	}
}

func TestQueuedInputFromPreviousSessionIsIgnored(t *testing.T) {
	g := New()
	oldSession := g.JoinWithUpdates("player", make(chan WorldUpdate, 1), make(chan any, 4))
	g.Input("player", oldSession, 1, 0, false)
	g.LeaveSession("player", oldSession)
	newUpdates := make(chan WorldUpdate, 1)
	g.JoinWithUpdates("player", newUpdates, make(chan any, 4))
	g.tick()
	update := <-newUpdates
	for _, entity := range update.Entities {
		if entity.ID == "player" && (entity.X != 0 || entity.Z != 0) {
			t.Fatalf("stale input moved the rejoined player: %+v", entity)
		}
	}
}
