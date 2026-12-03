package game

import (
	"math"
	"testing"
)

func TestMovementAndSlowClient(t *testing.T) {
	g := New()
	fast := make(chan []Entity, 2)
	slow := make(chan []Entity, 1)
	g.Join("fast", fast)
	g.Join("slow", slow)
	g.Input("fast", 3, 4)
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
	g.Input("fast", 0, 0)
	g.tick()
	if got := <-fast; len(got) != 1 || got[0].ID != "fast" {
		t.Fatalf("unexpected players: %+v", got)
	}
}
