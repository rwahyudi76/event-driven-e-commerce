package eventsourcing

import (
	"context"
	"fmt"
)

// Aggregate is implemented by every domain aggregate that participates in
// event sourcing. Aggregates never mutate state directly; they accumulate
// pending domain events and let the framework Apply each one in order.
//
// Workflow:
//  1. Load (or snapshot-restore) the aggregate.
//  2. Call business methods — each calls BaseAggregate.RecordEvent which
//     appends to uncommitted events.  The caller is responsible for also
//     calling Apply so in-memory state stays current.
//  3. Persist the uncommitted events via Store.AppendEvent.
//  4. Call ClearUncommitted after successful persistence.
type Aggregate interface {
	// AggregateID returns the unique identifier of this aggregate instance.
	AggregateID() string

	// Apply mutates the aggregate state in response to a StoredEvent.
	// Implementations must be deterministic and side-effect free.
	Apply(event StoredEvent)

	// Version returns the version number of the last applied event.
	// A freshly created aggregate has version 0.
	Version() int
}

// BaseAggregate can be embedded in concrete aggregate structs to satisfy
// the version-tracking and pending-events parts of the Aggregate interface.
//
// Example:
//
//	type Order struct {
//	    eventsourcing.BaseAggregate
//	    id     string
//	    status string
//	}
//
//	func (o *Order) AggregateID() string { return o.id }
//
//	func (o *Order) Apply(e eventsourcing.StoredEvent) {
//	    switch e.EventType {
//	    case "order.created":  o.status = "created"
//	    case "order.confirmed": o.status = "confirmed"
//	    }
//	    o.SetVersion(e.Version) // always call this last
//	}
type BaseAggregate struct {
	version           int
	uncommittedEvents []PendingEvent
}

// PendingEvent holds a domain event that has been recorded by a business
// method but not yet persisted to the store.
type PendingEvent struct {
	EventType string
	Payload   []byte
}

// Version returns the last persisted (or replayed) version number.
func (b *BaseAggregate) Version() int {
	return b.version
}

// SetVersion updates the version. Call this at the end of every Apply
// implementation so the base tracks the current position in the event stream.
func (b *BaseAggregate) SetVersion(v int) {
	b.version = v
}

// RecordEvent appends a pending event to the uncommitted list and increments
// the in-memory version counter.
//
// Note: RecordEvent does NOT call Apply. The caller's business method is
// expected to update in-memory state itself so the aggregate reflects the
// change immediately.
func (b *BaseAggregate) RecordEvent(eventType string, payload []byte) {
	b.uncommittedEvents = append(b.uncommittedEvents, PendingEvent{
		EventType: eventType,
		Payload:   payload,
	})
	b.version++
}

// UncommittedEvents returns all events recorded since the last call to
// ClearUncommitted.
func (b *BaseAggregate) UncommittedEvents() []PendingEvent {
	return b.uncommittedEvents
}

// ClearUncommitted resets the pending-events list after successful persistence.
func (b *BaseAggregate) ClearUncommitted() {
	b.uncommittedEvents = nil
}

// NextVersion returns version+1, i.e. the version number that the next
// AppendEvent call should use.
func (b *BaseAggregate) NextVersion() int {
	return b.version + 1
}

// ---------------------------------------------------------------------------
// Framework helpers
// ---------------------------------------------------------------------------

// Rehydrate replays a slice of StoredEvents onto an aggregate in ascending
// version order. It calls Apply for each event so the aggregate reaches the
// correct state.
func Rehydrate(agg Aggregate, events []StoredEvent) {
	for _, e := range events {
		agg.Apply(e)
	}
}

// CommittableAggregate extends Aggregate with the BaseAggregate helpers
// needed by PersistUncommitted.
type CommittableAggregate interface {
	Aggregate
	UncommittedEvents() []PendingEvent
	ClearUncommitted()
}

// PersistUncommitted writes all pending events from agg to the store and
// clears them on success.
//
// Version sequencing: the first uncommitted event uses agg.Version()+1 as its
// version (which is the current version after all already-applied events),
// and each subsequent event increments by one.
func PersistUncommitted(ctx context.Context, store *Store, agg CommittableAggregate) error {
	pending := agg.UncommittedEvents()
	if len(pending) == 0 {
		return nil
	}

	// Determine the starting version: the version BEFORE RecordEvent incremented
	// it.  Since RecordEvent already incremented agg.Version() for each pending
	// event, the starting version on disk is:
	//   currentVersion - len(pending) + 1
	startVersion := agg.Version() - len(pending) + 1

	for i, pe := range pending {
		ver := startVersion + i
		if err := store.AppendEvent(ctx, agg.AggregateID(), pe.EventType, pe.Payload, ver); err != nil {
			return fmt.Errorf("eventsourcing.PersistUncommitted: event %d (%s): %w",
				ver, pe.EventType, err)
		}
	}

	agg.ClearUncommitted()
	return nil
}
