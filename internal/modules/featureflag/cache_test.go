package featureflag

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
)

func newTestCache() *memCache {
	return &memCache{ttl: time.Minute, m: map[string]cacheEntry{}, now: time.Now}
}

func TestCacheGetSet(t *testing.T) {
	c := newTestCache()
	org := uuid.New()
	if _, ok := c.Get(org, "k"); ok {
		t.Fatal("empty cache should miss")
	}
	c.Set(org, "k", json.RawMessage("true"))
	v, ok := c.Get(org, "k")
	if !ok || string(v) != "true" {
		t.Fatalf("get after set = %s,%v", v, ok)
	}
}

func TestCacheTTLExpiry(t *testing.T) {
	now := time.Unix(0, 0)
	c := &memCache{ttl: 10 * time.Second, m: map[string]cacheEntry{}, now: func() time.Time { return now }}
	org := uuid.New()
	c.Set(org, "k", json.RawMessage("1"))
	now = now.Add(11 * time.Second)
	if _, ok := c.Get(org, "k"); ok {
		t.Fatal("entry past TTL must miss")
	}
}

func TestCacheInvalidate(t *testing.T) {
	c := newTestCache()
	org := uuid.New()
	c.Set(org, "k", json.RawMessage("1"))
	c.Invalidate(org, "k")
	if _, ok := c.Get(org, "k"); ok {
		t.Fatal("invalidated entry must miss")
	}
}

func TestCacheInvalidateFlagAcrossOrgs(t *testing.T) {
	c := newTestCache()
	a, b := uuid.New(), uuid.New()
	c.Set(a, "flag", json.RawMessage("1"))
	c.Set(b, "flag", json.RawMessage("1"))
	c.Set(a, "other", json.RawMessage("1"))
	c.InvalidateFlag("flag")
	if _, ok := c.Get(a, "flag"); ok {
		t.Fatal("org a flag should be dropped")
	}
	if _, ok := c.Get(b, "flag"); ok {
		t.Fatal("org b flag should be dropped")
	}
	if _, ok := c.Get(a, "other"); !ok {
		t.Fatal("unrelated flag must survive")
	}
}
