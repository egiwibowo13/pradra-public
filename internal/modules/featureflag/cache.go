package featureflag

import (
	"encoding/json"
	"sync"
	"time"

	"github.com/google/uuid"
)

// defaultCacheTTL bounds how long a resolved value may be served stale. Short by
// design: an explicit set/unset invalidates immediately (single-process
// monolith), and the TTL is only the ceiling for any path that bypasses
// invalidation. When the platform grows to multiple replicas, swap the in-memory
// Cache for a Redis-backed one (per CLAUDE.md §5) without touching the service.
const defaultCacheTTL = 30 * time.Second

// Cache is the resolution cache abstraction. The default implementation is an
// in-process TTL map; a Redis-backed implementation can replace it for
// cross-replica invalidation without changing the service.
type Cache interface {
	// Get returns a cached resolution and whether it was present/fresh.
	Get(orgID uuid.UUID, key string) (json.RawMessage, bool)
	// Set stores a resolved value.
	Set(orgID uuid.UUID, key string, value json.RawMessage)
	// Invalidate drops one org+key entry (called on set/unset of an override).
	Invalidate(orgID uuid.UUID, key string)
	// InvalidateFlag drops every org's entry for a key (called when a catalog
	// default changes, which shifts the effective value for orgs with no
	// override).
	InvalidateFlag(key string)
}

type cacheEntry struct {
	value   json.RawMessage
	expires time.Time
}

// memCache is a mutex-guarded TTL map keyed by "orgID|key".
type memCache struct {
	mu  sync.RWMutex
	ttl time.Duration
	m   map[string]cacheEntry
	now func() time.Time
}

// NewMemoryCache builds the default in-process cache.
func NewMemoryCache() Cache {
	return &memCache{
		ttl: defaultCacheTTL,
		m:   make(map[string]cacheEntry),
		now: func() time.Time { return time.Now() },
	}
}

func cacheKey(orgID uuid.UUID, key string) string { return orgID.String() + "|" + key }

func (c *memCache) Get(orgID uuid.UUID, key string) (json.RawMessage, bool) {
	c.mu.RLock()
	e, ok := c.m[cacheKey(orgID, key)]
	c.mu.RUnlock()
	if !ok || c.now().After(e.expires) {
		return nil, false
	}
	return e.value, true
}

func (c *memCache) Set(orgID uuid.UUID, key string, value json.RawMessage) {
	c.mu.Lock()
	c.m[cacheKey(orgID, key)] = cacheEntry{value: value, expires: c.now().Add(c.ttl)}
	c.mu.Unlock()
}

func (c *memCache) Invalidate(orgID uuid.UUID, key string) {
	c.mu.Lock()
	delete(c.m, cacheKey(orgID, key))
	c.mu.Unlock()
}

func (c *memCache) InvalidateFlag(key string) {
	suffix := "|" + key
	c.mu.Lock()
	for k := range c.m {
		if len(k) >= len(suffix) && k[len(k)-len(suffix):] == suffix {
			delete(c.m, k)
		}
	}
	c.mu.Unlock()
}
