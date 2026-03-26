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

// ErrSnapshotNotFound is returned by LoadSnapshot when no snapshot exists for
// the aggregate.
var ErrSnapshotNotFound = errors.New("eventsourcing: snapshot not found")

// Snapshot is a row from the aggregate_snapshots table.
type Snapshot struct {
	ID          string    `json:"id"`
	AggregateID string    `json:"aggregate_id"`
	Version     int       `json:"version"`
	State       []byte    `json:"state"`
	CreatedAt   time.Time `json:"created_at"`
}

// SnapshotStore handles reading and writing aggregate snapshots to PostgreSQL.
// Snapshots allow the system to skip replaying the full event history from
// version 1 by loading state at a known checkpoint and then replaying only
// the delta events since that version.
type SnapshotStore struct {
	db *pgxpool.Pool
}

// NewSnapshotStore returns a SnapshotStore backed by the given connection pool.
func NewSnapshotStore(db *pgxpool.Pool) *SnapshotStore {
	return &SnapshotStore{db: db}
}

// SaveSnapshot persists the serialised aggregate state at the given version.
// If a snapshot already exists for this aggregate, it is replaced so that
// only the latest snapshot is kept (UPSERT on aggregate_id).
func (s *SnapshotStore) SaveSnapshot(ctx context.Context, aggregateID string, version int, state []byte) error {
	if aggregateID == "" {
		return fmt.Errorf("eventsourcing.SaveSnapshot: aggregateID must not be empty")
	}
	if version < 1 {
		return fmt.Errorf("eventsourcing.SaveSnapshot: version must be >= 1")
	}

	id := uuid.NewString()

	const q = `
	INSERT INTO aggregate_snapshots (id, aggregate_id, version, state)
	VALUES ($1, $2, $3, $4)
	ON CONFLICT (aggregate_id)
	DO UPDATE SET
		id         = EXCLUDED.id,
		version    = EXCLUDED.version,
		state      = EXCLUDED.state,
		created_at = NOW()
	WHERE aggregate_snapshots.version < EXCLUDED.version
	`
	_, err := s.db.Exec(ctx, q, id, aggregateID, version, state)
	if err != nil {
		return fmt.Errorf("eventsourcing.SaveSnapshot: %w", err)
	}
	return nil
}

// LoadSnapshot returns the most recent snapshot for the aggregate.
// Returns ErrSnapshotNotFound if no snapshot exists yet.
func (s *SnapshotStore) LoadSnapshot(ctx context.Context, aggregateID string) (*Snapshot, error) {
	const q = `
	SELECT id, aggregate_id, version, state, created_at
	FROM   aggregate_snapshots
	WHERE  aggregate_id = $1
	`
	var snap Snapshot
	err := s.db.QueryRow(ctx, q, aggregateID).Scan(
		&snap.ID,
		&snap.AggregateID,
		&snap.Version,
		&snap.State,
		&snap.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrSnapshotNotFound
		}
		return nil, fmt.Errorf("eventsourcing.LoadSnapshot: %w", err)
	}
	return &snap, nil
}

// DeleteSnapshot removes the snapshot for an aggregate. Useful during
// testing or when a schema migration requires snapshot invalidation.
func (s *SnapshotStore) DeleteSnapshot(ctx context.Context, aggregateID string) error {
	const q = `DELETE FROM aggregate_snapshots WHERE aggregate_id = $1`
	_, err := s.db.Exec(ctx, q, aggregateID)
	if err != nil {
		return fmt.Errorf("eventsourcing.DeleteSnapshot: %w", err)
	}
	return nil
}

// RehydrateWithSnapshot is a high-level helper that:
//  1. Tries to load the latest snapshot for the aggregate.
//  2. If found, applies the snapshot state via applySnapshot, then loads only
//     the events since the snapshot version.
//  3. If not found, loads all events from version 1.
//
// applySnapshot is a caller-supplied function that restores the aggregate's
// in-memory state from the raw snapshot bytes (e.g. JSON unmarshal).
func RehydrateWithSnapshot(
	ctx context.Context,
	agg Aggregate,
	store *Store,
	snapStore *SnapshotStore,
	applySnapshot func(state []byte) error,
) error {
	aggregateID := agg.AggregateID()

	snap, err := snapStore.LoadSnapshot(ctx, aggregateID)
	if err != nil && !errors.Is(err, ErrSnapshotNotFound) {
		return fmt.Errorf("eventsourcing.RehydrateWithSnapshot: load snapshot: %w", err)
	}

	var events []StoredEvent

	if snap != nil {
		// Restore state from snapshot bytes.
		if applyErr := applySnapshot(snap.State); applyErr != nil {
			return fmt.Errorf("eventsourcing.RehydrateWithSnapshot: apply snapshot: %w", applyErr)
		}
		// Load only the delta events after the snapshot version.
		events, err = store.LoadEventsSince(ctx, aggregateID, snap.Version)
	} else {
		// No snapshot — full event replay from the beginning.
		events, err = store.LoadEvents(ctx, aggregateID)
	}

	if err != nil {
		return fmt.Errorf("eventsourcing.RehydrateWithSnapshot: load events: %w", err)
	}

	// Apply each event to bring the aggregate up to date.
	Rehydrate(agg, events)
	return nil
}
