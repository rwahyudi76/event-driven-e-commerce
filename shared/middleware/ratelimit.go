package middleware

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	defaultLimit  = 100              // requests
	defaultWindow = 60 * time.Second // sliding window size
)

// RateLimiter holds the Redis client and window configuration.
type RateLimiter struct {
	rdb    *redis.Client
	limit  int
	window time.Duration
}

// NewRateLimiter creates a RateLimiter with the given Redis client. Use limit=0
// to fall back to the default of 100 req/min.
func NewRateLimiter(rdb *redis.Client, limit int, window time.Duration) *RateLimiter {
	if limit <= 0 {
		limit = defaultLimit
	}
	if window <= 0 {
		window = defaultWindow
	}
	return &RateLimiter{rdb: rdb, limit: limit, window: window}
}

// RateLimit returns an HTTP middleware that enforces a per-user sliding-window
// rate limit backed by Redis. The user identity key is the authenticated user
// ID when present, otherwise the remote IP address.
//
// On limit breach the middleware returns HTTP 429 with a Retry-After header
// indicating the number of seconds until the window resets.
func (rl *RateLimiter) RateLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()

		// Identify the caller — prefer authenticated user ID.
		key := UserIDFromContext(ctx)
		if key == "" {
			key = r.RemoteAddr
		}
		redisKey := fmt.Sprintf("rl:%s", key)

		now := time.Now()
		windowStart := now.Add(-rl.window)

		pipe := rl.rdb.Pipeline()
		// Remove entries outside the sliding window.
		pipe.ZRemRangeByScore(ctx, redisKey, "0", strconv.FormatInt(windowStart.UnixMilli(), 10))
		// Add this request.
		pipe.ZAdd(ctx, redisKey, redis.Z{Score: float64(now.UnixMilli()), Member: now.UnixNano()})
		// Count requests in the current window.
		countCmd := pipe.ZCard(ctx, redisKey)
		// Expire the key slightly after the window to avoid orphaned keys.
		pipe.Expire(ctx, redisKey, rl.window+time.Second)

		if _, err := pipe.Exec(ctx); err != nil && err != redis.Nil {
			// On Redis failure, allow the request through (fail open).
			next.ServeHTTP(w, r)
			return
		}

		count := countCmd.Val()
		remaining := int64(rl.limit) - count
		if remaining < 0 {
			remaining = 0
		}
		resetAt := now.Add(rl.window)

		w.Header().Set("X-RateLimit-Limit", strconv.Itoa(rl.limit))
		w.Header().Set("X-RateLimit-Remaining", strconv.FormatInt(remaining, 10))
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(resetAt.Unix(), 10))

		if count > int64(rl.limit) {
			retryAfter := int(time.Until(resetAt).Seconds()) + 1
			w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			http.Error(w, `{"error":"rate limit exceeded"}`, http.StatusTooManyRequests)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// RateLimitMiddleware is a convenience wrapper that creates a RateLimiter and
// returns the middleware function directly, for use with chi.Use().
func RateLimitMiddleware(rdb *redis.Client, limit int, window time.Duration) func(http.Handler) http.Handler {
	rl := NewRateLimiter(rdb, limit, window)
	return rl.RateLimit
}
