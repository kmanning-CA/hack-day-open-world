package world

import (
	"sync"
	"testing"
)

func TestCacheConcurrentRequests(t *testing.T) {
	cache := NewCache(42)
	coords := []struct{ x, z int64 }{{0, 0}, {-2, 3}, {5, -1}}
	want := make([]Chunk, len(coords))
	for i, p := range coords {
		want[i] = GenChunk(42, p.x, p.z)
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			for j := 0; j < 4; j++ {
				idx := (i + j) % len(coords)
				p := coords[idx]
				if got := cache.Get(p.x, p.z); got != want[idx] {
					t.Errorf("wrong chunk at %v", p)
				}
			}
		}(i)
	}
	close(start)
	wg.Wait()
	// Callers receive a copy, not mutable access to cached storage.
	copy := cache.Get(0, 0)
	copy[0][0] = -1
	if cache.Get(0, 0) != want[0] {
		t.Fatal("caller changed cached chunk")
	}
}

func TestCacheEvictsLeastRecentlyUsedChunk(t *testing.T) {
	cache := NewCacheWithCapacity(42, 2)
	cache.Get(0, 0)
	cache.Get(1, 0)
	cache.Get(0, 0) // Make (0, 0) more recent than (1, 0).
	cache.Get(2, 0)

	if _, exists := cache.chunks[chunkKey{x: 1, z: 0}]; exists {
		t.Fatal("least recently used chunk was not evicted")
	}
	if _, exists := cache.chunks[chunkKey{x: 0, z: 0}]; !exists {
		t.Fatal("recently used chunk was evicted")
	}
	if len(cache.chunks) != 2 {
		t.Fatalf("cache has %d entries, want capacity 2", len(cache.chunks))
	}
}
