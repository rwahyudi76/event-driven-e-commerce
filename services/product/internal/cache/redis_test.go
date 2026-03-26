package cache_test

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// In-memory fake cache that mirrors ProductCache behaviour without Redis.
// Tests exercise cache-aside logic: hit, miss, invalidation, TTL expiry,
// pattern delete, and Redis-down fallback.
// ---------------------------------------------------------------------------

type cacheEntry struct {
	value     any
	expiresAt time.Time
}

type fakeCache struct {
	mu      sync.Mutex
	store   map[string]cacheEntry
	offline bool // simulate Redis being down
}

func newFakeCache() *fakeCache {
	return &fakeCache{store: make(map[string]cacheEntry)}
}

func (c *fakeCache) Get(_ context.Context, key string) (any, bool) {
	if c.offline {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.store[key]
	if !ok || time.Now().After(e.expiresAt) {
		return nil, false
	}
	return e.value, true
}

func (c *fakeCache) Set(_ context.Context, key string, v any, ttl time.Duration) {
	if c.offline {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.store[key] = cacheEntry{value: v, expiresAt: time.Now().Add(ttl)}
}

func (c *fakeCache) Delete(_ context.Context, key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.store, key)
}

func (c *fakeCache) DeletePattern(_ context.Context, pattern string) {
	// Strip trailing wildcard for simple prefix matching.
	prefix := pattern
	if len(prefix) > 0 && prefix[len(prefix)-1] == '*' {
		prefix = prefix[:len(prefix)-1]
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for k := range c.store {
		if len(k) >= len(prefix) && k[:len(prefix)] == prefix {
			delete(c.store, k)
		}
	}
}

// ---------------------------------------------------------------------------
// Fake database — represents the authoritative source of truth.
// ---------------------------------------------------------------------------

type fakeProductDB struct {
	products map[string]map[string]any
	queries  int
}

func newFakeProductDB() *fakeProductDB {
	return &fakeProductDB{products: make(map[string]map[string]any)}
}

func (db *fakeProductDB) seed(id string, data map[string]any) {
	db.products[id] = data
}

func (db *fakeProductDB) FindByID(_ context.Context, id string) (map[string]any, bool) {
	db.queries++
	p, ok := db.products[id]
	return p, ok
}

// ---------------------------------------------------------------------------
// Cache-aside helper that exercises the cache + db together.
// Mirrors the pattern used in product handlers.
// ---------------------------------------------------------------------------

func getProduct(ctx context.Context, cache *fakeCache, db *fakeProductDB, id string) (map[string]any, bool) {
	key := "product:" + id

	// Cache hit.
	if v, ok := cache.Get(ctx, key); ok {
		if m, ok := v.(map[string]any); ok {
			return m, true
		}
		// Deserialise if stored as JSON-round-tripped map.
		b, _ := json.Marshal(v)
		var m map[string]any
		if json.Unmarshal(b, &m) == nil {
			return m, true
		}
	}

	// Cache miss — fall back to DB.
	p, ok := db.FindByID(ctx, id)
	if !ok {
		return nil, false
	}
	cache.Set(ctx, key, p, 5*time.Minute)
	return p, true
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestCacheHit(t *testing.T) {
	// Arrange
	ctx := context.Background()
	cache := newFakeCache()
	db := newFakeProductDB()
	db.seed("p1", map[string]any{"id": "p1", "name": "Widget"})

	// Pre-warm the cache.
	cache.Set(ctx, "product:p1", map[string]any{"id": "p1", "name": "Widget"}, 5*time.Minute)

	// Act
	_, ok := getProduct(ctx, cache, db, "p1")

	// Assert
	if !ok {
		t.Fatal("expected cache hit to return a product")
	}
	if db.queries != 0 {
		t.Errorf("expected 0 DB queries on cache hit, got %d", db.queries)
	}
}

func TestCacheMiss_FallsToDb(t *testing.T) {
	// Arrange
	ctx := context.Background()
	cache := newFakeCache()
	db := newFakeProductDB()
	db.seed("p2", map[string]any{"id": "p2", "name": "Gadget"})

	// Act
	p, ok := getProduct(ctx, cache, db, "p2")

	// Assert
	if !ok {
		t.Fatal("expected product from DB on cache miss")
	}
	if p["id"] != "p2" {
		t.Errorf("expected id=p2, got %v", p["id"])
	}
	if db.queries != 1 {
		t.Errorf("expected exactly 1 DB query on cache miss, got %d", db.queries)
	}

	// A second fetch should hit the cache now.
	db.queries = 0
	getProduct(ctx, cache, db, "p2")
	if db.queries != 0 {
		t.Errorf("expected 0 DB queries on second fetch (should be cached), got %d", db.queries)
	}
}

func TestCacheInvalidation_OnUpdate(t *testing.T) {
	// Arrange
	ctx := context.Background()
	cache := newFakeCache()
	db := newFakeProductDB()
	db.seed("p3", map[string]any{"id": "p3", "name": "OldName"})

	// Warm the cache.
	getProduct(ctx, cache, db, "p3")
	db.queries = 0

	// Simulate product update: invalidate cache, update DB.
	cache.Delete(ctx, "product:p3")
	db.products["p3"]["name"] = "NewName"

	// Act — re-fetch after invalidation
	p, ok := getProduct(ctx, cache, db, "p3")

	// Assert
	if !ok {
		t.Fatal("expected product after invalidation")
	}
	if p["name"] != "NewName" {
		t.Errorf("expected NewName after cache invalidation, got %v", p["name"])
	}
	if db.queries != 1 {
		t.Errorf("expected 1 DB query after invalidation, got %d", db.queries)
	}
}

func TestCacheInvalidation_OnDelete(t *testing.T) {
	// Arrange
	ctx := context.Background()
	cache := newFakeCache()
	db := newFakeProductDB()
	db.seed("p4", map[string]any{"id": "p4", "name": "ToDelete"})
	getProduct(ctx, cache, db, "p4")

	// Simulate soft-delete: remove from DB and invalidate cache.
	delete(db.products, "p4")
	cache.Delete(ctx, "product:p4")

	// Act
	_, ok := getProduct(ctx, cache, db, "p4")

	// Assert
	if ok {
		t.Error("expected not found after deletion, but got a product")
	}
}

func TestTTL_Expiry(t *testing.T) {
	// Arrange
	ctx := context.Background()
	cache := newFakeCache()

	// Set an entry with a 1-nanosecond TTL so it expires immediately.
	cache.Set(ctx, "product:ttl", map[string]any{"id": "ttl"}, time.Nanosecond)
	time.Sleep(2 * time.Millisecond)

	// Act
	_, ok := cache.Get(ctx, "product:ttl")

	// Assert
	if ok {
		t.Error("expected cache miss after TTL expiry")
	}
}

func TestPatternDelete_ListCache(t *testing.T) {
	// Arrange
	ctx := context.Background()
	cache := newFakeCache()

	// Seed several list-cache keys and one non-list key.
	cache.Set(ctx, "products:list:p1:ps20:cat::q:", map[string]any{}, time.Minute)
	cache.Set(ctx, "products:list:p2:ps20:cat::q:", map[string]any{}, time.Minute)
	cache.Set(ctx, "product:singleton", map[string]any{}, time.Minute)

	// Act — delete all list keys via pattern.
	cache.DeletePattern(ctx, "products:list:*")

	// Assert — list keys gone, singleton key intact.
	if _, ok := cache.Get(ctx, "products:list:p1:ps20:cat::q:"); ok {
		t.Error("list cache key 1 should have been deleted")
	}
	if _, ok := cache.Get(ctx, "products:list:p2:ps20:cat::q:"); ok {
		t.Error("list cache key 2 should have been deleted")
	}
	if _, ok := cache.Get(ctx, "product:singleton"); !ok {
		t.Error("singleton product key should NOT have been deleted")
	}
}

func TestRedisDown_FallbackToDB(t *testing.T) {
	// Arrange
	ctx := context.Background()
	cache := newFakeCache()
	cache.offline = true // simulate Redis being unavailable
	db := newFakeProductDB()
	db.seed("p5", map[string]any{"id": "p5", "name": "Fallback"})

	// Act — cache is offline so every request falls through to DB.
	p, ok := getProduct(ctx, cache, db, "p5")

	// Assert
	if !ok {
		t.Fatal("expected product from DB even when cache is offline")
	}
	if p["id"] != "p5" {
		t.Errorf("expected id=p5, got %v", p["id"])
	}
	if db.queries != 1 {
		t.Errorf("expected 1 DB query when cache offline, got %d", db.queries)
	}

	// A second fetch must still hit the DB because caching is disabled.
	db.queries = 0
	getProduct(ctx, cache, db, "p5")
	if db.queries != 1 {
		t.Errorf("expected DB to be queried again when cache offline, got %d queries", db.queries)
	}
}
