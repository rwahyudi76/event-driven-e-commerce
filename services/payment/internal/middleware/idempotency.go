package middleware

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

const (
	idempotencyTTL    = 24 * time.Hour
	idempotencyPrefix = "payment:idempotency:"
)

// IdempotencyMiddleware guards the payment consumer against duplicate event
// deliveries. Each order ID is recorded in Redis after the first successful
// processing attempt; subsequent deliveries with the same order ID are skipped.
type IdempotencyMiddleware struct {
	rdb    *redis.Client
	logger *zap.Logger
}

// NewIdempotencyMiddleware constructs an IdempotencyMiddleware.
func NewIdempotencyMiddleware(rdb *redis.Client, logger *zap.Logger) *IdempotencyMiddleware {
	return &IdempotencyMiddleware{rdb: rdb, logger: logger}
}

// Check returns (true, nil) when the given orderID has already been processed.
// Returns (false, nil) when the key does not exist (first-time processing).
// A Redis error causes (false, err) — the caller should proceed but log the
// error so processing is not blocked by a transient Redis failure.
func (m *IdempotencyMiddleware) Check(ctx context.Context, orderID string) (bool, error) {
	key := m.key(orderID)
	val, err := m.rdb.Get(ctx, key).Result()
	if errors.Is(err, redis.Nil) {
		return false, nil // key does not exist — first delivery
	}
	if err != nil {
		m.logger.Error("idempotency: redis GET failed",
			zap.String("key", key), zap.Error(err))
		return false, fmt.Errorf("idempotency.Check: %w", err)
	}

	m.logger.Debug("idempotency: duplicate detected",
		zap.String("order_id", orderID),
		zap.String("recorded_at", val),
	)
	return true, nil
}

// Set writes the idempotency key for orderID with a 24-hour TTL.
// The value is the RFC3339 timestamp of when the key was first set, useful
// for debugging stale keys.
func (m *IdempotencyMiddleware) Set(ctx context.Context, orderID string) error {
	key := m.key(orderID)
	value := time.Now().UTC().Format(time.RFC3339Nano)

	if err := m.rdb.Set(ctx, key, value, idempotencyTTL).Err(); err != nil {
		m.logger.Error("idempotency: redis SET failed",
			zap.String("key", key), zap.Error(err))
		return fmt.Errorf("idempotency.Set: %w", err)
	}

	m.logger.Debug("idempotency: key set",
		zap.String("order_id", orderID),
		zap.Duration("ttl", idempotencyTTL),
	)
	return nil
}

// Delete removes the idempotency key for orderID. Useful in test scenarios
// or when a payment must be retried after a manual reset.
func (m *IdempotencyMiddleware) Delete(ctx context.Context, orderID string) error {
	key := m.key(orderID)
	if err := m.rdb.Del(ctx, key).Err(); err != nil {
		return fmt.Errorf("idempotency.Delete: %w", err)
	}
	m.logger.Info("idempotency: key deleted", zap.String("order_id", orderID))
	return nil
}

// TTL returns the remaining time-to-live for an idempotency key.
// Returns -2 if the key does not exist.
func (m *IdempotencyMiddleware) TTL(ctx context.Context, orderID string) (time.Duration, error) {
	ttl, err := m.rdb.TTL(ctx, m.key(orderID)).Result()
	if err != nil {
		return 0, fmt.Errorf("idempotency.TTL: %w", err)
	}
	return ttl, nil
}

// key builds the canonical Redis key for an order idempotency record.
func (m *IdempotencyMiddleware) key(orderID string) string {
	return idempotencyPrefix + orderID
}
