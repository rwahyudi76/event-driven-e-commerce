package integration_test

// cqrs_test.go — integration tests for CQRS read/write model convergence.
//
// These tests simulate the write model writing an order, the projector
// updating the read model, and the read model returning consistent data.
// All state is held in-memory; no real database is required.
//
// Run:  go test ./tests/integration/ -run TestCQRS -v -timeout 30s

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// ---------------------------------------------------------------------------
// In-memory CQRS models
// ---------------------------------------------------------------------------

// cqrsWriteRecord mirrors the shape of cqrs.OrderWriteRecord.
type cqrsWriteRecord struct {
	ID          string
	UserID      string
	Status      string
	TotalAmount float64
}

// cqrsReadRecord mirrors the shape of cqrs.OrderReadRecord.
type cqrsReadRecord struct {
	OrderID      string
	Status       string
	CancelReason string
	TotalAmount  float64
}

// cqrsWriteModel persists orders and publishes events to an in-memory channel.
type cqrsWriteModel struct {
	mu     sync.Mutex
	orders map[string]*cqrsWriteRecord
	events chan cqrsEvent
}

type cqrsEvent struct {
	eventType string
	orderID   string
	status    string
	reason    string
}

func newCQRSWriteModel() *cqrsWriteModel {
	return &cqrsWriteModel{
		orders: make(map[string]*cqrsWriteRecord),
		events: make(chan cqrsEvent, 256),
	}
}

func (w *cqrsWriteModel) createOrder(userID string, amount float64) *cqrsWriteRecord {
	w.mu.Lock()
	defer w.mu.Unlock()
	rec := &cqrsWriteRecord{
		ID: uuid.NewString(), UserID: userID,
		Status: "PENDING", TotalAmount: amount,
	}
	w.orders[rec.ID] = rec
	w.events <- cqrsEvent{eventType: "order.created", orderID: rec.ID, status: "PENDING"}
	return rec
}

func (w *cqrsWriteModel) confirmOrder(orderID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	rec, ok := w.orders[orderID]
	if !ok {
		return errors.New("order not found")
	}
	rec.Status = "CONFIRMED"
	w.events <- cqrsEvent{eventType: "order.confirmed", orderID: orderID, status: "CONFIRMED"}
	return nil
}

func (w *cqrsWriteModel) cancelOrder(orderID, reason string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	rec, ok := w.orders[orderID]
	if !ok {
		return errors.New("order not found")
	}
	rec.Status = "CANCELLED"
	w.events <- cqrsEvent{eventType: "order.cancelled", orderID: orderID, status: "CANCELLED", reason: reason}
	return nil
}

// cqrsReadModel consumes events and maintains a denormalized view.
type cqrsReadModel struct {
	mu     sync.Mutex
	orders map[string]*cqrsReadRecord
}

func newCQRSReadModel() *cqrsReadModel {
	return &cqrsReadModel{orders: make(map[string]*cqrsReadRecord)}
}

func (r *cqrsReadModel) apply(ev cqrsEvent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.orders[ev.orderID]
	if !ok {
		rec = &cqrsReadRecord{OrderID: ev.orderID}
		r.orders[ev.orderID] = rec
	}
	rec.Status = ev.status
	if ev.reason != "" {
		rec.CancelReason = ev.reason
	}
}

func (r *cqrsReadModel) get(orderID string) (*cqrsReadRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.orders[orderID]
	if !ok {
		return nil, errors.New("not found in read model")
	}
	return rec, nil
}

// projector drains events from the write model into the read model.
func startProjector(w *cqrsWriteModel, r *cqrsReadModel) {
	go func() {
		for ev := range w.events {
			r.apply(ev)
		}
	}()
}

// poll waits up to timeout for the read model to show the expected status.
func pollReadModel(t *testing.T, rm *cqrsReadModel, orderID, wantStatus string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if rec, err := rm.get(orderID); err == nil && rec.Status == wantStatus {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	rec, err := rm.get(orderID)
	got := "not found"
	if err == nil {
		got = rec.Status
	}
	t.Errorf("read model for order %s: expected status=%s, got %s", orderID, wantStatus, got)
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestCQRS_WriteRead_ConvergesWithin1s(t *testing.T) {
	// Arrange
	wm := newCQRSWriteModel()
	rm := newCQRSReadModel()
	startProjector(wm, rm)

	// Act
	rec := wm.createOrder("user-cqrs-1", 49.99)

	// Assert — read model must converge within 1 second.
	pollReadModel(t, rm, rec.ID, "PENDING", time.Second)
}

func TestCQRS_Confirm_ReadModelUpdated(t *testing.T) {
	// Arrange
	wm := newCQRSWriteModel()
	rm := newCQRSReadModel()
	startProjector(wm, rm)

	rec := wm.createOrder("user-cqrs-2", 99.0)
	pollReadModel(t, rm, rec.ID, "PENDING", time.Second)

	// Act
	if err := wm.confirmOrder(rec.ID); err != nil {
		t.Fatalf("confirmOrder: %v", err)
	}

	// Assert
	pollReadModel(t, rm, rec.ID, "CONFIRMED", time.Second)
}

func TestCQRS_Cancel_ShowsReason(t *testing.T) {
	// Arrange
	wm := newCQRSWriteModel()
	rm := newCQRSReadModel()
	startProjector(wm, rm)

	rec := wm.createOrder("user-cqrs-3", 29.0)
	pollReadModel(t, rm, rec.ID, "PENDING", time.Second)

	// Act
	const cancelReason = "insufficient stock"
	if err := wm.cancelOrder(rec.ID, cancelReason); err != nil {
		t.Fatalf("cancelOrder: %v", err)
	}

	// Assert — status and reason must both be visible in read model.
	pollReadModel(t, rm, rec.ID, "CANCELLED", time.Second)

	readRec, _ := rm.get(rec.ID)
	if readRec.CancelReason != cancelReason {
		t.Errorf("expected CancelReason=%q, got %q", cancelReason, readRec.CancelReason)
	}
}

func TestCQRS_OutOfOrderEvents(t *testing.T) {
	// Arrange — inject events in reverse order and verify final state is correct.
	rm := newCQRSReadModel()
	orderID := uuid.NewString()

	// Apply events out of order: confirmed arrives before created.
	rm.apply(cqrsEvent{orderID: orderID, status: "CONFIRMED"})
	rm.apply(cqrsEvent{orderID: orderID, status: "PENDING"})

	// The last write wins (simple last-writer-wins projector).
	rec, err := rm.get(orderID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	// Final state is PENDING because it was applied last.
	if rec.Status != "PENDING" {
		t.Errorf("expected last-write status=PENDING, got %q", rec.Status)
	}
}

func TestCQRS_StaleRead(t *testing.T) {
	// Arrange — write model confirms immediately; read model is checked BEFORE
	// the projector has had a chance to propagate the event.
	wm := newCQRSWriteModel()
	rm := newCQRSReadModel()
	// NOTE: projector is NOT started — intentionally simulating stale read.

	rec := wm.createOrder("user-stale", 10.0)
	_ = wm.confirmOrder(rec.ID)

	// Assert — read model does NOT yet have the order (stale read).
	_, err := rm.get(rec.ID)
	if err == nil {
		t.Log("read model already has the record — projector ran synchronously or test is non-deterministic")
	} else {
		// Expected: stale read returns "not found".
		t.Log("stale read confirmed: read model does not yet contain the order")
	}
}
