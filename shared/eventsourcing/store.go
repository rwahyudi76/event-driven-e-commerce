// Package eventsourcing provides an append-only event store backed by
// PostgreSQL, together with aggregate base types and snapshot support.
package eventsourcing

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrVersionConflict is returned when the caller supplies a version that
// already exists for the given aggregate — a concurrency guard.
var ErrVersionConflict = errors.New("eventsourcing: version conflict")

// StoredEvent is a single row from the event_store table.
type StoredEvent struct {
	ID          string    `json:"id"`
	AggregateID string    `json:"aggregate_id"`
	EventType   string    `json:"event_type"`
	Payload     []byte    `json:"payload"`
	Version     int       `json:"version"`
	CreatedAt   time.Time `json:"created_at"`
}

// Store is an append-only event store backed by a PostgreSQL connection pool.
type Store struct {
	db *pgxpool.Pool
}

// NewStore creates a new Store using the given pgxpool.Pool.
func NewStore(db *pgxpool.Pool) *Store {
	return &Store{db: db}
}

// AppendEvent appends a single event for an aggregate at the given version.
// version must be exactly one greater than the current highest version for
// the aggregate; otherwise ErrVersionConflict is returned.
//
// The insert uses a CTE that checks the current max version atomically to
// prevent concurrent appends at the same version.
func (s *Store) AppendEvent(ctx context.Context, aggregateID, eventType string, payload []byte, version int) error {
	if aggregateID == "" {
		return fmt.Errorf("eventsourcing: aggregateID must not be empty")
	}
	if eventType == "" {
		return fmt.Errorf("eventsourcing: eventType must not be empty")
	}
	if version < 1 {
		return fmt.Errorf("eventsourcing: version must be >= 1, got %d", version)
	}

	id := uuid.NewString()

	// The CTE checks the current max version to enforce sequential ordering.
	// If a row with the requested version already exists, the INSERT is a no-op
	// and we treat that as a conflict.
	const q = `
	WITH current AS (
		SELECT COALESCE(MAX(version), 0) AS max_version
		FROM   event_store
		WHERE  aggregate_id = $1
	)
	INSERT INTO event_store (id, aggregate_id, event_type, payload, version)
	SELECT $2, $1, $3, $4, $5
	FROM   current
	WHERE  current.max_version = $5 - 1
	`

	tag, err := s.db.Exec(ctx, q, aggregateID, id, eventType, payload, version)
	if err != nil {
		return fmt.Errorf("eventsourcing.AppendEvent: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("%w: aggregate %s version %d", ErrVersionConflict, aggregateID, version)
	}
	return nil
}

// LoadEvents returns all events for an aggregate in ascending version order.
func (s *Store) LoadEvents(ctx context.Context, aggregateID string) ([]StoredEvent, error) {
	const q = `
	SELECT id, aggregate_id, event_type, payload, version, created_at
	FROM   event_store
	WHERE  aggregate_id = $1
	ORDER  BY version ASC
	`
	return s.queryEvents(ctx, q, aggregateID)
}

// LoadEventsSince returns all events for an aggregate whose version is strictly
// greater than sinceVersion, in ascending version order. Useful when a
// snapshot exists at sinceVersion and only delta events need to be replayed.
func (s *Store) LoadEventsSince(ctx context.Context, aggregateID string, sinceVersion int) ([]StoredEvent, error) {
	const q = `
	SELECT id, aggregate_id, event_type, payload, version, created_at
	FROM   event_store
	WHERE  aggregate_id = $1
	  AND  version      > $2
	ORDER  BY version ASC
	`
	rows, err := s.db.Query(ctx, q, aggregateID, sinceVersion)
	if err != nil {
		return nil, fmt.Errorf("eventsourcing.LoadEventsSince: %w", err)
	}
	defer rows.Close()
	return scanEvents(rows)
}

// queryEvents is a shared helper that runs q with aggregateID as the single
// bind parameter and scans all result rows into []StoredEvent.
func (s *Store) queryEvents(ctx context.Context, q, aggregateID string) ([]StoredEvent, error) {
	rows, err := s.db.Query(ctx, q, aggregateID)
	if err != nil {
		return nil, fmt.Errorf("eventsourcing.LoadEvents: %w", err)
	}
	defer rows.Close()
	return scanEvents(rows)
}

// scanEvents scans pgx rows into a slice of StoredEvent.
func scanEvents(rows pgx.Rows) ([]StoredEvent, error) {
	var events []StoredEvent
	for rows.Next() {
		var e StoredEvent
		if err := rows.Scan(
			&e.ID,
			&e.AggregateID,
			&e.EventType,
			&e.Payload,
			&e.Version,
			&e.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("eventsourcing: scan: %w", err)
		}
		events = append(events, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("eventsourcing: rows: %w", err)
	}
	return events, nil
}
