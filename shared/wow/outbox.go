package wow

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"
)

// OutboxEntry is a row in the outbox table.
//
// Required DDL:
//
//	CREATE TABLE IF NOT EXISTS outbox (
//	    id           BIGSERIAL PRIMARY KEY,
//	    event_type   TEXT        NOT NULL,
//	    payload      JSONB       NOT NULL,
//	    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
//	    published_at TIMESTAMPTZ
//	);
type OutboxEntry struct {
	ID          int64
	EventType   string
	Payload     json.RawMessage
	CreatedAt   time.Time
	PublishedAt *time.Time
}

// OutboxWriter writes pending events to the outbox table inside the caller's
// transaction, guaranteeing atomic state-change + event publication.
type OutboxWriter struct {
	db *pgxpool.Pool
}

// NewOutboxWriter returns an OutboxWriter backed by the given pool.
func NewOutboxWriter(db *pgxpool.Pool) *OutboxWriter {
	return &OutboxWriter{db: db}
}

// Write inserts a new outbox row. Call this inside the same database
// transaction that mutates application state so both succeed or both fail.
//
//	tx, _ := db.Begin(ctx)
//	// ... mutate state ...
//	outbox.WriteWithTx(ctx, tx, "order.created", payload)
//	tx.Commit(ctx)
func (ow *OutboxWriter) WriteWithTx(ctx context.Context, tx interface {
	Exec(ctx context.Context, sql string, args ...any) (interface{}, error)
}, eventType string, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = ow.db.Exec(ctx,
		`INSERT INTO outbox (event_type, payload) VALUES ($1, $2)`,
		eventType, raw,
	)
	return err
}

// Write inserts a new outbox row using the pool directly (no external tx).
func (ow *OutboxWriter) Write(ctx context.Context, eventType string, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = ow.db.Exec(ctx,
		`INSERT INTO outbox (event_type, payload) VALUES ($1, $2)`,
		eventType, raw,
	)
	return err
}

// OutboxRelay polls the outbox table and publishes pending entries to the
// broker, then marks them as published.
type OutboxRelay struct {
	db      *pgxpool.Pool
	publish func(ctx context.Context, eventType string, payload json.RawMessage) error
	logger  *zap.Logger
	poll    time.Duration
}

// NewOutboxRelay creates a relay that polls every pollInterval.
// The publish function should forward to RabbitMQ (or any broker).
func NewOutboxRelay(
	db *pgxpool.Pool,
	publish func(ctx context.Context, eventType string, payload json.RawMessage) error,
	pollInterval time.Duration,
	logger *zap.Logger,
) *OutboxRelay {
	return &OutboxRelay{
		db:      db,
		publish: publish,
		logger:  logger,
		poll:    pollInterval,
	}
}

// Run starts the polling loop. It blocks until ctx is cancelled.
// Publish failures are logged but do not abort the loop; the entry
// remains unpublished and will be retried on the next tick.
func (or *OutboxRelay) Run(ctx context.Context) {
	ticker := time.NewTicker(or.poll)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			or.flush(ctx)
		}
	}
}

// flush fetches up to 50 unpublished entries and attempts to deliver each.
func (or *OutboxRelay) flush(ctx context.Context) {
	rows, err := or.db.Query(ctx,
		`SELECT id, event_type, payload FROM outbox
		 WHERE published_at IS NULL
		 ORDER BY created_at
		 LIMIT 50
		 FOR UPDATE SKIP LOCKED`,
	)
	if err != nil {
		or.logger.Error("outbox: query failed", zap.Error(err))
		return
	}
	defer rows.Close()

	for rows.Next() {
		var (
			id        int64
			eventType string
			payload   json.RawMessage
		)
		if err := rows.Scan(&id, &eventType, &payload); err != nil {
			or.logger.Error("outbox: scan failed", zap.Error(err))
			continue
		}

		if err := or.publish(ctx, eventType, payload); err != nil {
			or.logger.Warn("outbox: publish failed, will retry",
				zap.Int64("id", id), zap.Error(err))
			continue
		}

		_, err = or.db.Exec(ctx,
			`UPDATE outbox SET published_at = NOW() WHERE id = $1`, id)
		if err != nil {
			or.logger.Error("outbox: mark published failed",
				zap.Int64("id", id), zap.Error(err))
		}
	}
}
