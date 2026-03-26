package eventsourcing_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"gitlab.com/w11ga/event-driven-ecommerce/shared/eventsourcing"
)

// ---------------------------------------------------------------------------
// Helpers — in-memory store stubs for unit testing without a live database
// ---------------------------------------------------------------------------

// memoryStore is an in-memory implementation that mirrors the PostgreSQL Store
// contract so unit tests can run without a real database.
type memoryStore struct {
	events []eventsourcing.StoredEvent
}

func newMemoryStore() *memoryStore { return &memoryStore{} }

func (m *memoryStore) AppendEvent(_ context.Context, aggregateID, eventType string, payload []byte, version int) error {
	for _, e := range m.events {
		if e.AggregateID == aggregateID && e.Version == version {
			return eventsourcing.ErrVersionConflict
		}
	}
	m.events = append(m.events, eventsourcing.StoredEvent{
		ID:          "id-" + aggregateID + "-" + string(rune(version)),
		AggregateID: aggregateID,
		EventType:   eventType,
		Payload:     payload,
		Version:     version,
		CreatedAt:   time.Now().UTC(),
	})
	return nil
}

func (m *memoryStore) LoadEvents(_ context.Context, aggregateID string) ([]eventsourcing.StoredEvent, error) {
	var out []eventsourcing.StoredEvent
	for _, e := range m.events {
		if e.AggregateID == aggregateID {
			out = append(out, e)
		}
	}
	sortByVersion(out)
	return out, nil
}

func (m *memoryStore) LoadEventsSince(_ context.Context, aggregateID string, sinceVersion int) ([]eventsourcing.StoredEvent, error) {
	var out []eventsourcing.StoredEvent
	for _, e := range m.events {
		if e.AggregateID == aggregateID && e.Version > sinceVersion {
			out = append(out, e)
		}
	}
	sortByVersion(out)
	return out, nil
}

func sortByVersion(events []eventsourcing.StoredEvent) {
	for i := 1; i < len(events); i++ {
		for j := i; j > 0 && events[j].Version < events[j-1].Version; j-- {
			events[j], events[j-1] = events[j-1], events[j]
		}
	}
}

// memorySnapshotStore is an in-memory implementation of snapshot persistence.
type memorySnapshotStore struct {
	snaps map[string]*eventsourcing.Snapshot
}

func newMemorySnapshotStore() *memorySnapshotStore {
	return &memorySnapshotStore{snaps: make(map[string]*eventsourcing.Snapshot)}
}

func (m *memorySnapshotStore) SaveSnapshot(_ context.Context, aggregateID string, version int, state []byte) error {
	existing, ok := m.snaps[aggregateID]
	if ok && existing.Version >= version {
		return nil // do not regress
	}
	m.snaps[aggregateID] = &eventsourcing.Snapshot{
		ID:          "snap-" + aggregateID,
		AggregateID: aggregateID,
		Version:     version,
		State:       state,
		CreatedAt:   time.Now().UTC(),
	}
	return nil
}

func (m *memorySnapshotStore) LoadSnapshot(_ context.Context, aggregateID string) (*eventsourcing.Snapshot, error) {
	snap, ok := m.snaps[aggregateID]
	if !ok {
		return nil, eventsourcing.ErrSnapshotNotFound
	}
	return snap, nil
}

// ---------------------------------------------------------------------------
// Concrete aggregate for tests
// ---------------------------------------------------------------------------

type testAggregate struct {
	eventsourcing.BaseAggregate
	id     string
	state  string
	events []string
}

func newTestAggregate(id string) *testAggregate {
	return &testAggregate{id: id}
}

func (a *testAggregate) AggregateID() string { return a.id }

func (a *testAggregate) Apply(e eventsourcing.StoredEvent) {
	var payload map[string]string
	_ = json.Unmarshal(e.Payload, &payload)
	if v, ok := payload["state"]; ok {
		a.state = v
	}
	a.events = append(a.events, e.EventType)
	a.SetVersion(e.Version)
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestAppendEvent_FirstEvent(t *testing.T) {
	store := newMemoryStore()
	ctx := context.Background()

	payload := mustMarshal(t, map[string]string{"state": "created"})
	err := store.AppendEvent(ctx, "agg-1", "order.created", payload, 1)
	if err != nil {
		t.Fatalf("AppendEvent version 1: unexpected error: %v", err)
	}

	evts, _ := store.LoadEvents(ctx, "agg-1")
	if len(evts) != 1 {
		t.Fatalf("expected 1 event, got %d", len(evts))
	}
	if evts[0].EventType != "order.created" {
		t.Errorf("expected event type 'order.created', got %q", evts[0].EventType)
	}
	if evts[0].Version != 1 {
		t.Errorf("expected version 1, got %d", evts[0].Version)
	}
}

func TestAppendEvent_MultipleVersions_OrderedOnLoad(t *testing.T) {
	store := newMemoryStore()
	ctx := context.Background()
	aggID := "agg-ordering"

	types := []string{"order.created", "stock.reserved", "payment.completed", "order.confirmed"}
	for i, typ := range types {
		payload := mustMarshal(t, map[string]string{"state": typ})
		if err := store.AppendEvent(ctx, aggID, typ, payload, i+1); err != nil {
			t.Fatalf("AppendEvent v%d: %v", i+1, err)
		}
	}

	evts, err := store.LoadEvents(ctx, aggID)
	if err != nil {
		t.Fatalf("LoadEvents: %v", err)
	}
	if len(evts) != len(types) {
		t.Fatalf("expected %d events, got %d", len(types), len(evts))
	}
	for i, e := range evts {
		if e.Version != i+1 {
			t.Errorf("event %d: expected version %d, got %d", i, i+1, e.Version)
		}
		if e.EventType != types[i] {
			t.Errorf("event %d: expected type %q, got %q", i, types[i], e.EventType)
		}
	}
}

func TestAppendEvent_VersionConflict(t *testing.T) {
	store := newMemoryStore()
	ctx := context.Background()

	payload := mustMarshal(t, map[string]string{"state": "created"})
	_ = store.AppendEvent(ctx, "agg-conflict", "order.created", payload, 1)

	// Attempt to append another event at the same version (1) — must fail.
	err := store.AppendEvent(ctx, "agg-conflict", "order.created", payload, 1)
	if !errors.Is(err, eventsourcing.ErrVersionConflict) {
		t.Fatalf("expected ErrVersionConflict, got %v", err)
	}
}

func TestLoadEventsSince_ReturnsDelta(t *testing.T) {
	store := newMemoryStore()
	ctx := context.Background()
	aggID := "agg-since"

	for i := 1; i <= 5; i++ {
		payload := mustMarshal(t, map[string]string{"state": "v" + string(rune('0'+i))})
		_ = store.AppendEvent(ctx, aggID, "event", payload, i)
	}

	// Since version 3 → expect versions 4 and 5 only.
	evts, err := store.LoadEventsSince(ctx, aggID, 3)
	if err != nil {
		t.Fatalf("LoadEventsSince: %v", err)
	}
	if len(evts) != 2 {
		t.Fatalf("expected 2 events since v3, got %d", len(evts))
	}
	if evts[0].Version != 4 {
		t.Errorf("first event should be v4, got v%d", evts[0].Version)
	}
	if evts[1].Version != 5 {
		t.Errorf("second event should be v5, got v%d", evts[1].Version)
	}
}

func TestRehydrate_AppliesEventsInOrder(t *testing.T) {
	store := newMemoryStore()
	ctx := context.Background()
	aggID := "agg-rehydrate"

	steps := []struct {
		typ   string
		state string
	}{
		{"order.created", "created"},
		{"stock.reserved", "stock_reserved"},
		{"order.confirmed", "confirmed"},
	}
	for i, s := range steps {
		payload := mustMarshal(t, map[string]string{"state": s.state})
		_ = store.AppendEvent(ctx, aggID, s.typ, payload, i+1)
	}

	agg := newTestAggregate(aggID)
	evts, _ := store.LoadEvents(ctx, aggID)
	eventsourcing.Rehydrate(agg, evts)

	if agg.Version() != 3 {
		t.Errorf("expected version 3 after rehydration, got %d", agg.Version())
	}
	if agg.state != "confirmed" {
		t.Errorf("expected state 'confirmed', got %q", agg.state)
	}
	if len(agg.events) != 3 {
		t.Errorf("expected 3 applied events, got %d", len(agg.events))
	}
}

func TestSaveSnapshot_AndLoad(t *testing.T) {
	snapStore := newMemorySnapshotStore()
	ctx := context.Background()

	state := mustMarshal(t, map[string]string{"state": "confirmed"})
	if err := snapStore.SaveSnapshot(ctx, "agg-snap", 5, state); err != nil {
		t.Fatalf("SaveSnapshot: %v", err)
	}

	snap, err := snapStore.LoadSnapshot(ctx, "agg-snap")
	if err != nil {
		t.Fatalf("LoadSnapshot: %v", err)
	}
	if snap.Version != 5 {
		t.Errorf("expected version 5, got %d", snap.Version)
	}
	if snap.AggregateID != "agg-snap" {
		t.Errorf("expected aggregate_id 'agg-snap', got %q", snap.AggregateID)
	}

	var restored map[string]string
	if err := json.Unmarshal(snap.State, &restored); err != nil {
		t.Fatalf("unmarshal snapshot state: %v", err)
	}
	if restored["state"] != "confirmed" {
		t.Errorf("expected state 'confirmed', got %q", restored["state"])
	}
}

func TestLoadSnapshot_NotFound(t *testing.T) {
	snapStore := newMemorySnapshotStore()
	_, err := snapStore.LoadSnapshot(context.Background(), "nonexistent")
	if !errors.Is(err, eventsourcing.ErrSnapshotNotFound) {
		t.Errorf("expected ErrSnapshotNotFound, got %v", err)
	}
}

func TestSaveSnapshot_DoesNotRegrass(t *testing.T) {
	snapStore := newMemorySnapshotStore()
	ctx := context.Background()

	state5 := mustMarshal(t, map[string]string{"state": "v5"})
	_ = snapStore.SaveSnapshot(ctx, "agg-regress", 5, state5)

	// Attempt to save an older version — should be silently ignored.
	state3 := mustMarshal(t, map[string]string{"state": "v3"})
	_ = snapStore.SaveSnapshot(ctx, "agg-regress", 3, state3)

	snap, _ := snapStore.LoadSnapshot(ctx, "agg-regress")
	if snap.Version != 5 {
		t.Errorf("snapshot should remain at version 5 after attempting to save v3, got v%d", snap.Version)
	}
}

func TestSnapshotAndDeltaReplay(t *testing.T) {
	store := newMemoryStore()
	snapStore := newMemorySnapshotStore()
	ctx := context.Background()
	aggID := "agg-delta"

	// Append 5 events.
	for i := 1; i <= 5; i++ {
		payload := mustMarshal(t, map[string]string{"state": "v" + string(rune('0'+i))})
		_ = store.AppendEvent(ctx, aggID, "event", payload, i)
	}

	// Save snapshot at version 3.
	snapState := mustMarshal(t, map[string]string{"state": "v3"})
	_ = snapStore.SaveSnapshot(ctx, aggID, 3, snapState)

	// Append 2 more events after the snapshot.
	for i := 6; i <= 7; i++ {
		payload := mustMarshal(t, map[string]string{"state": "v" + string(rune('0'+i))})
		_ = store.AppendEvent(ctx, aggID, "event", payload, i)
	}

	// Simulate rehydration from snapshot + delta.
	snap, _ := snapStore.LoadSnapshot(ctx, aggID)
	agg := newTestAggregate(aggID)

	// Apply snapshot state.
	var snapRestored map[string]string
	_ = json.Unmarshal(snap.State, &snapRestored)
	agg.state = snapRestored["state"]
	agg.SetVersion(snap.Version)

	// Load only delta events since snapshot version.
	deltaEvts, _ := store.LoadEventsSince(ctx, aggID, snap.Version)
	eventsourcing.Rehydrate(agg, deltaEvts)

	// After snapshot (v3) + delta (v4,v5 from original + v6,v7), final version is 7.
	// But the store was appended up to v7, and delta since v3 gives v4,v5,v6,v7 = 4 events.
	if agg.Version() != 7 {
		t.Errorf("expected version 7, got %d", agg.Version())
	}
	if len(deltaEvts) != 4 {
		t.Errorf("expected 4 delta events (v4-v7), got %d", len(deltaEvts))
	}
}

// NewStoreFromPool creates an eventsourcing.Store for integration tests.
// Skips if no DATABASE_URL is set.
func newStoreFromPool(t *testing.T, db *pgxpool.Pool) *eventsourcing.Store {
	t.Helper()
	return eventsourcing.NewStore(db)
}

// mustMarshal serialises v to JSON and fails the test on error.
func mustMarshal(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("mustMarshal: %v", err)
	}
	return b
}
