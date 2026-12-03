package world

import "sync"

type chunkKey struct{ x, z int64 }
type cacheEntry struct {
	ready chan struct{}
	chunk Chunk
}

// Cache stores chunks for a single world seed. Concurrent requests for the
// same chunk share one generation; generation never holds the cache lock.
type Cache struct {
	seed   int64
	mu     sync.Mutex
	chunks map[chunkKey]*cacheEntry
}

func NewCache(seed int64) *Cache {
	return &Cache{seed: seed, chunks: make(map[chunkKey]*cacheEntry)}
}

func (c *Cache) Get(cx, cz int64) Chunk {
	key := chunkKey{cx, cz}
	c.mu.Lock()
	entry, exists := c.chunks[key]
	if !exists {
		entry = &cacheEntry{ready: make(chan struct{})}
		c.chunks[key] = entry
	}
	c.mu.Unlock()
	if exists {
		<-entry.ready
		return entry.chunk
	}
	entry.chunk = GenChunk(c.seed, cx, cz)
	close(entry.ready)
	return entry.chunk
}
