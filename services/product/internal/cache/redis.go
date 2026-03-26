package cache

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

const (
	productTTL = 5 * time.Minute
	listTTL    = 2 * time.Minute

	productKeyPrefix = "product:"
	listKeyPrefix    = "products:list:"
)

// ProductCache implements a cache-aside pattern for products.
// On reads: check Redis first, on miss fetch from DB (handled by caller), set Redis.
// On writes: invalidate affected keys.
type ProductCache struct {
	rdb    *redis.Client
	logger *zap.Logger
}

// NewProductCache returns a ready ProductCache.
func NewProductCache(rdb *redis.Client, logger *zap.Logger) *ProductCache {
	return &ProductCache{rdb: rdb, logger: logger}
}

// Get fetches a cached value by key and unmarshals it into a map.
// Returns (nil, false) on a cache miss or deserialisation failure.
func (c *ProductCache) Get(ctx context.Context, key string) (any, bool) {
	val, err := c.rdb.Get(ctx, key).Bytes()
	if err != nil {
		if err != redis.Nil {
			c.logger.Warn("cache.Get: redis error", zap.String("key", key), zap.Error(err))
		}
		return nil, false
	}

	var out any
	if err := json.Unmarshal(val, &out); err != nil {
		c.logger.Warn("cache.Get: unmarshal error", zap.String("key", key), zap.Error(err))
		return nil, false
	}
	return out, true
}

// Set serialises v and stores it in Redis with the appropriate TTL.
// List keys (prefixed with listKeyPrefix) get a shorter TTL.
func (c *ProductCache) Set(ctx context.Context, key string, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		c.logger.Warn("cache.Set: marshal error", zap.String("key", key), zap.Error(err))
		return
	}

	ttl := productTTL
	if len(key) > len(listKeyPrefix) && key[:len(listKeyPrefix)] == listKeyPrefix {
		ttl = listTTL
	}

	if err := c.rdb.Set(ctx, key, b, ttl).Err(); err != nil {
		c.logger.Warn("cache.Set: redis error", zap.String("key", key), zap.Error(err))
	}
}

// Delete removes a single key from the cache.
func (c *ProductCache) Delete(ctx context.Context, key string) {
	if err := c.rdb.Del(ctx, key).Err(); err != nil {
		c.logger.Warn("cache.Delete: redis error", zap.String("key", key), zap.Error(err))
	}
}

// DeletePattern removes all keys matching a glob pattern using SCAN + DEL.
// This is used to invalidate all paginated list caches after a write.
func (c *ProductCache) DeletePattern(ctx context.Context, pattern string) {
	var cursor uint64
	for {
		keys, nextCursor, err := c.rdb.Scan(ctx, cursor, pattern, 100).Result()
		if err != nil {
			c.logger.Warn("cache.DeletePattern: scan error", zap.String("pattern", pattern), zap.Error(err))
			return
		}
		if len(keys) > 0 {
			if err := c.rdb.Del(ctx, keys...).Err(); err != nil {
				c.logger.Warn("cache.DeletePattern: del error", zap.Error(err))
			}
		}
		if nextCursor == 0 {
			break
		}
		cursor = nextCursor
	}
}

// ---- Key builders ----------------------------------------------------------

// ProductKey returns the Redis key for a single product.
func ProductKey(id string) string {
	return productKeyPrefix + id
}

// ListKey returns a deterministic cache key for a paginated list query.
func ListKey(page, pageSize int, category, search string) string {
	return fmt.Sprintf("%sp%d:ps%d:cat:%s:q:%s", listKeyPrefix, page, pageSize, category, search)
}

// ListPattern returns the glob pattern to match all paginated list keys.
func ListPattern() string {
	return listKeyPrefix + "*"
}
