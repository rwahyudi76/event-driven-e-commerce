package wow

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// StoredEvent is a row in the event_store append-only table.
type StoredEvent struct {
	ID            int64           `json:"id"`
	EventID       string          `json:"event_id"`
	EventType     string          `json:"event_type"`
	CorrelationID string          `json:"correlation_id"`
	Payload       json.RawMessage `json:"payload"`
	PublishedAt   *time.Time      `json:"published_at,omitempty"`
	CreatedAt     time.Time       `json:"created_at"`
}

// EventStore wraps a PostgreSQL pool and provides append-only event
// persistence plus replay capabilities.
//
// Required DDL (run once):
//
//	CREATE TABLE IF NOT EXISTS event_store (
//	    id            BIGSERIAL PRIMARY KEY,
//	    event_id      TEXT        NOT NULL UNIQUE,
//	    event_type    TEXT        NOT NULL,
//	    correlation_id TEXT       NOT NULL,
//	    payload       JSONB       NOT NULL,
//	    published_at  TIMESTAMPTZ,
//	    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
//	);
//	CREATE INDEX IF NOT EXISTS idx_es_correlation ON event_store(correlation_id);
type EventStore struct {
	db      *pgxpool.Pool
	publish func(ctx context.Context, eventType string, payload json.RawMessage) error
}

// NewEventStore creates an EventStore backed by pool.
// The publish func is called when replaying an event back to the broker.
func NewEventStore(db *pgxpool.Pool, publish func(ctx context.Context, eventType string, payload json.RawMessage) error) *EventStore {
	return &EventStore{db: db, publish: publish}
}

// Append persists a new event to the store. eventID must be globally unique
// (use the Event.ID from the events package).
func (es *EventStore) Append(ctx context.Context, eventID, eventType, correlationID string, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = es.db.Exec(ctx,
		`INSERT INTO event_store (event_id, event_type, correlation_id, payload)
		 VALUES ($1, $2, $3, $4)
		 ON CONFLICT (event_id) DO NOTHING`,
		eventID, eventType, correlationID, raw,
	)
	return err
}

// MarkPublished stamps published_at on a row after successful broker delivery.
func (es *EventStore) MarkPublished(ctx context.Context, id int64) error {
	now := time.Now().UTC()
	_, err := es.db.Exec(ctx,
		`UPDATE event_store SET published_at = $1 WHERE id = $2`,
		now, id,
	)
	return err
}

// ListByCorrelation returns all events matching correlation_id, ordered by
// created_at ascending — ready for saga reconstruction.
func (es *EventStore) ListByCorrelation(ctx context.Context, correlationID string) ([]StoredEvent, error) {
	rows, err := es.db.Query(ctx,
		`SELECT id, event_id, event_type, correlation_id, payload, published_at, created_at
		 FROM event_store WHERE correlation_id = $1 ORDER BY created_at`,
		correlationID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []StoredEvent
	for rows.Next() {
		var e StoredEvent
		if err := rows.Scan(&e.ID, &e.EventID, &e.EventType, &e.CorrelationID,
			&e.Payload, &e.PublishedAt, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// Replay re-publishes the event with the given store row ID to the broker.
func (es *EventStore) Replay(ctx context.Context, id int64) error {
	var e StoredEvent
	err := es.db.QueryRow(ctx,
		`SELECT id, event_id, event_type, correlation_id, payload, published_at, created_at
		 FROM event_store WHERE id = $1`, id,
	).Scan(&e.ID, &e.EventID, &e.EventType, &e.CorrelationID,
		&e.Payload, &e.PublishedAt, &e.CreatedAt)
	if err != nil {
		return err
	}
	if err := es.publish(ctx, e.EventType, e.Payload); err != nil {
		return err
	}
	return es.MarkPublished(ctx, id)
}

// -- HTTP handlers ----------------------------------------------------------

// ListHandler handles GET /admin/events?correlation_id=X
func (es *EventStore) ListHandler(w http.ResponseWriter, r *http.Request) {
	corrID := r.URL.Query().Get("correlation_id")
	if corrID == "" {
		http.Error(w, "correlation_id query param required", http.StatusBadRequest)
		return
	}
	evts, err := es.ListByCorrelation(r.Context(), corrID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(evts)
}

type replayRequest struct {
	EventID int64 `json:"event_id"`
}

// ReplayHandler handles POST /admin/events/replay { event_id }
func (es *EventStore) ReplayHandler(w http.ResponseWriter, r *http.Request) {
	var req replayRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if err := es.Replay(r.Context(), req.EventID); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "replayed"})
}
