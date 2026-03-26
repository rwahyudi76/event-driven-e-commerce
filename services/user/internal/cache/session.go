package cache

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

const (
	// maxSessionsPerUser limits the number of concurrent refresh tokens a
	// single user may hold. The oldest session is evicted when the cap is hit.
	maxSessionsPerUser = 5

	sessionSetKeyPrefix  = "sessions:"    // ZSET: user_id → {tokenHash → expiry score}
	blacklistKeyPrefix   = "blacklist:"   // plain key: tokenHash → "1"
)

// SessionStore manages refresh token sessions in Redis.
// It uses a sorted set per user (score = unix expiry) capped at maxSessionsPerUser,
// and a plain key per blacklisted token hash.
type SessionStore struct {
	rdb    *redis.Client
	logger *zap.Logger
}

// NewSessionStore returns a ready SessionStore.
func NewSessionStore(rdb *redis.Client, logger *zap.Logger) *SessionStore {
	return &SessionStore{rdb: rdb, logger: logger}
}

// Store adds a refresh token hash to the user's session set.
// If the user already has maxSessionsPerUser sessions, the oldest one is removed.
func (s *SessionStore) Store(ctx context.Context, userID, tokenHash string, ttl time.Duration) error {
	key := sessionSetKeyPrefix + userID
	score := float64(time.Now().Add(ttl).Unix())

	pipe := s.rdb.Pipeline()

	// Add the new session with expiry score.
	pipe.ZAdd(ctx, key, redis.Z{Score: score, Member: tokenHash})

	// Keep the set TTL in sync with the longest-lived token.
	pipe.Expire(ctx, key, ttl)

	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("SessionStore.Store: %w", err)
	}

	// Cap to maxSessionsPerUser by removing the lowest-scored (oldest) entries.
	count, err := s.rdb.ZCard(ctx, key).Result()
	if err != nil {
		return fmt.Errorf("SessionStore.Store: ZCard: %w", err)
	}
	if count > maxSessionsPerUser {
		excess := count - maxSessionsPerUser
		if err := s.rdb.ZRemRangeByRank(ctx, key, 0, excess-1).Err(); err != nil {
			s.logger.Warn("SessionStore.Store: could not evict old sessions",
				zap.String("user_id", userID),
				zap.Error(err),
			)
		}
	}

	return nil
}

// Blacklist marks a token hash as revoked so rotation cannot reuse it.
// The key is set with the same TTL as the token so it auto-expires.
func (s *SessionStore) Blacklist(ctx context.Context, tokenHash string, ttl time.Duration) error {
	key := blacklistKeyPrefix + tokenHash
	if err := s.rdb.Set(ctx, key, "1", ttl).Err(); err != nil {
		return fmt.Errorf("SessionStore.Blacklist: %w", err)
	}
	return nil
}

// IsBlacklisted returns true if the token hash is present in the blacklist.
func (s *SessionStore) IsBlacklisted(ctx context.Context, tokenHash string) bool {
	key := blacklistKeyPrefix + tokenHash
	val, err := s.rdb.Exists(ctx, key).Result()
	if err != nil {
		s.logger.Warn("SessionStore.IsBlacklisted: redis error", zap.Error(err))
		return false // fail-open: let DB validation be the fallback
	}
	return val > 0
}

// DeleteAllSessions removes the entire session set for a user (logout-all).
// Individual token hashes are NOT blacklisted here because the DB revocation
// already covers them — this just clears the Redis projection.
func (s *SessionStore) DeleteAllSessions(ctx context.Context, userID string) error {
	key := sessionSetKeyPrefix + userID
	if err := s.rdb.Del(ctx, key).Err(); err != nil {
		return fmt.Errorf("SessionStore.DeleteAllSessions: %w", err)
	}
	return nil
}

// ActiveSessionCount returns the number of live sessions for a user.
// Useful for dashboards or debugging; not in the hot path.
func (s *SessionStore) ActiveSessionCount(ctx context.Context, userID string) (int64, error) {
	key := sessionSetKeyPrefix + userID
	// Remove expired entries first (score < now).
	now := float64(time.Now().Unix())
	_ = s.rdb.ZRemRangeByScore(ctx, key, "-inf", fmt.Sprintf("%f", now))

	count, err := s.rdb.ZCard(ctx, key).Result()
	if err != nil {
		return 0, fmt.Errorf("SessionStore.ActiveSessionCount: %w", err)
	}
	return count, nil
}
