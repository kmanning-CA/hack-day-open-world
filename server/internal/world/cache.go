package world

import (
	"container/list"
	"sync"
)

const DefaultCacheCapacity = 1024

type chunkKey struct{ x, z int64 }
type cacheEntry struct {
	ready      chan struct{}
	chunk      Chunk
	lruElement *list.Element
}

// Cache stores chunks for a single world seed. Concurrent requests for the
// same chunk share one generation; generation never holds the cache lock.
type Cache struct {
	seed     int64
	capacity int
	mu       sync.Mutex
	chunks   map[chunkKey]*cacheEntry
	lru      *list.List
}

func NewCache(seed int64) *Cache {
	return NewCacheWithCapacity(seed, DefaultCacheCapacity)
}

func NewCacheWithCapacity(seed int64, capacity int) *Cache {
	if capacity < 1 {
		capacity = 1
	}
	return &Cache{
		seed:     seed,
		capacity: capacity,
		chunks:   make(map[chunkKey]*cacheEntry),
		lru:      list.New(),
	}
}

func (c *Cache) Get(cx, cz int64) Chunk {
	key := chunkKey{cx, cz}
	c.mu.Lock()
	entry, exists := c.chunks[key]
	if !exists {
		entry = &cacheEntry{ready: make(chan struct{})}
		c.chunks[key] = entry
	} else if entry.lruElement != nil {
		c.lru.MoveToFront(entry.lruElement)
	}
	c.mu.Unlock()
	if exists {
		<-entry.ready
		return entry.chunk
	}
	chunk := GenChunk(c.seed, cx, cz)
	c.mu.Lock()
	entry.chunk = chunk
	entry.lruElement = c.lru.PushFront(key)
	close(entry.ready)
	c.evictLocked()
	c.mu.Unlock()
	return entry.chunk
}

func (c *Cache) evictLocked() {
	for len(c.chunks) > c.capacity {
		oldest := c.lru.Back()
		if oldest == nil {
			return
		}
		key := oldest.Value.(chunkKey)
		c.lru.Remove(oldest)
		delete(c.chunks, key)
	}
}
