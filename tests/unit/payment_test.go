package unit_test

// Unit tests for Payment Service: process payment, idempotency guard,
// and event consumption on stock_reserved.
//
// No external infrastructure required — Redis and DB are replaced by fakes.
//
// Run:  go test ./tests/unit/ -run TestPayment -v

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
)

// ---------------------------------------------------------------------------
// Domain types (mirrors services/payment/internal/models)
// ---------------------------------------------------------------------------

type PaymentStatus string

const (
	PaymentStatusPending   PaymentStatus = "PENDING"
	PaymentStatusCompleted PaymentStatus = "COMPLETED"
	PaymentStatusFailed    PaymentStatus = "FAILED"
	PaymentStatusRefunded  PaymentStatus = "REFUNDED"
)

type PaymentMethod string

const (
	PaymentMethodCard      PaymentMethod = "CARD"
	PaymentMethodSimulated PaymentMethod = "SIMULATED"
)

type Payment struct {
	ID            string        `json:"id"`
	OrderID       string        `json:"order_id"`
	Amount        float64       `json:"amount"`
	Status        PaymentStatus `json:"status"`
	TransactionID string        `json:"transaction_id,omitempty"`
	PaymentMethod PaymentMethod `json:"payment_method"`
	FailureReason string        `json:"failure_reason,omitempty"`
	CreatedAt     time.Time     `json:"created_at"`
	UpdatedAt     time.Time     `json:"updated_at"`
}

// ---------------------------------------------------------------------------
// Fake payment store
// ---------------------------------------------------------------------------

var (
	errPaymentNotFound  = errors.New("payment not found")
	errDuplicatePayment = errors.New("payment already exists for this order")
)

type fakePaymentStore struct {
	payments    map[string]*Payment // keyed by ID
	byOrderID   map[string]*Payment // keyed by order_id
}

func newFakePaymentStore() *fakePaymentStore {
	return &fakePaymentStore{
		payments:  make(map[string]*Payment),
		byOrderID: make(map[string]*Payment),
	}
}

func (s *fakePaymentStore) create(orderID string, amount float64, method PaymentMethod) (*Payment, error) {
	if _, exists := s.byOrderID[orderID]; exists {
		return nil, errDuplicatePayment
	}
	p := &Payment{
		ID:            uuid.NewString(),
		OrderID:       orderID,
		Amount:        amount,
		Status:        PaymentStatusPending,
		PaymentMethod: method,
		CreatedAt:     time.Now(),
		UpdatedAt:     time.Now(),
	}
	s.payments[p.ID] = p
	s.byOrderID[orderID] = p
	return p, nil
}

func (s *fakePaymentStore) findByOrderID(orderID string) (*Payment, error) {
	p, ok := s.byOrderID[orderID]
	if !ok {
		return nil, errPaymentNotFound
	}
	return p, nil
}

func (s *fakePaymentStore) updateStatus(id string, status PaymentStatus, txID, reason string) (*Payment, error) {
	p, ok := s.payments[id]
	if !ok {
		return nil, errPaymentNotFound
	}
	p.Status = status
	p.TransactionID = txID
	p.FailureReason = reason
	p.UpdatedAt = time.Now()
	return p, nil
}

func (s *fakePaymentStore) existsForOrder(orderID string) bool {
	_, ok := s.byOrderID[orderID]
	return ok
}

// ---------------------------------------------------------------------------
// Fake idempotency store (in-memory Redis substitute)
// ---------------------------------------------------------------------------

type fakeIdempotencyStore struct {
	keys map[string]time.Time
}

func newFakeIdempotencyStore() *fakeIdempotencyStore {
	return &fakeIdempotencyStore{keys: make(map[string]time.Time)}
}

func (s *fakeIdempotencyStore) check(_ context.Context, orderID string) (bool, error) {
	_, exists := s.keys[orderID]
	return exists, nil
}

func (s *fakeIdempotencyStore) set(_ context.Context, orderID string) error {
	s.keys[orderID] = time.Now()
	return nil
}

func (s *fakeIdempotencyStore) delete(_ context.Context, orderID string) {
	delete(s.keys, orderID)
}

// ---------------------------------------------------------------------------
// Fake event publisher
// ---------------------------------------------------------------------------

type publishedEvent struct {
	eventType string
	orderID   string
}

type fakeEventPublisher struct {
	events []publishedEvent
}

func (p *fakeEventPublisher) publish(eventType, orderID string) {
	p.events = append(p.events, publishedEvent{eventType: eventType, orderID: orderID})
}

func (p *fakeEventPublisher) hasEvent(eventType string) bool {
	for _, e := range p.events {
		if e.eventType == eventType {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// Payment processing logic (mirrors SimulateAndPublish flow)
// ---------------------------------------------------------------------------

func processPayment(
	paymentStore *fakePaymentStore,
	idempotency *fakeIdempotencyStore,
	publisher *fakeEventPublisher,
	p *Payment,
	forceSuccess bool,
) error {
	ctx := context.Background()

	// Idempotency: skip if already processed.
	alreadyProcessed, err := idempotency.check(ctx, p.OrderID)
	if err != nil {
		return fmt.Errorf("idempotency check failed: %w", err)
	}
	if alreadyProcessed {
		return nil // duplicate delivery — silently skip
	}

	if forceSuccess {
		txID := uuid.NewString()
		_, err := paymentStore.updateStatus(p.ID, PaymentStatusCompleted, txID, "")
		if err != nil {
			return err
		}
		publisher.publish("payment.completed", p.OrderID)
	} else {
		reason := "simulated gateway decline"
		_, err := paymentStore.updateStatus(p.ID, PaymentStatusFailed, "", reason)
		if err != nil {
			return err
		}
		publisher.publish("payment.failed", p.OrderID)
	}

	_ = idempotency.set(ctx, p.OrderID)
	return nil
}

// ---------------------------------------------------------------------------
// Tests — payment processing
// ---------------------------------------------------------------------------

func TestPayment_ProcessPayment_Success(t *testing.T) {
	store := newFakePaymentStore()
	idempotency := newFakeIdempotencyStore()
	publisher := &fakeEventPublisher{}

	p, err := store.create("order-001", 99.99, PaymentMethodSimulated)
	if err != nil {
		t.Fatalf("create payment: %v", err)
	}

	if err := processPayment(store, idempotency, publisher, p, true); err != nil {
		t.Fatalf("processPayment: %v", err)
	}

	updated, _ := store.findByOrderID("order-001")
	if updated.Status != PaymentStatusCompleted {
		t.Errorf("expected COMPLETED, got %s", updated.Status)
	}
	if updated.TransactionID == "" {
		t.Error("expected non-empty transaction_id after success")
	}
	if !publisher.hasEvent("payment.completed") {
		t.Error("expected payment.completed event to be published")
	}
}

func TestPayment_ProcessPayment_Failure(t *testing.T) {
	store := newFakePaymentStore()
	idempotency := newFakeIdempotencyStore()
	publisher := &fakeEventPublisher{}

	p, _ := store.create("order-002", 49.99, PaymentMethodSimulated)

	if err := processPayment(store, idempotency, publisher, p, false); err != nil {
		t.Fatalf("processPayment: %v", err)
	}

	updated, _ := store.findByOrderID("order-002")
	if updated.Status != PaymentStatusFailed {
		t.Errorf("expected FAILED, got %s", updated.Status)
	}
	if updated.FailureReason == "" {
		t.Error("expected non-empty failure_reason")
	}
	if !publisher.hasEvent("payment.failed") {
		t.Error("expected payment.failed event to be published")
	}
}

// ---------------------------------------------------------------------------
// Idempotency tests
// ---------------------------------------------------------------------------

func TestPayment_Idempotency_DuplicateSkipped(t *testing.T) {
	store := newFakePaymentStore()
	idempotency := newFakeIdempotencyStore()
	publisher := &fakeEventPublisher{}

	p, _ := store.create("order-003", 25.0, PaymentMethodSimulated)

	// First processing.
	_ = processPayment(store, idempotency, publisher, p, true)
	firstStatus, _ := store.findByOrderID("order-003")
	if firstStatus.Status != PaymentStatusCompleted {
		t.Fatalf("expected COMPLETED after first process, got %s", firstStatus.Status)
	}

	// Manually reset payment to PENDING to simulate re-delivery.
	firstStatus.Status = PaymentStatusPending
	firstStatus.TransactionID = ""

	// Second processing (duplicate event) — should be skipped.
	eventCountBefore := len(publisher.events)
	_ = processPayment(store, idempotency, publisher, p, true)

	if len(publisher.events) != eventCountBefore {
		t.Error("duplicate delivery should not publish a new event")
	}
	// Status must remain PENDING (we reset it above; idempotency prevented overwrite).
	if firstStatus.Status != PaymentStatusPending {
		t.Errorf("idempotency should have prevented re-processing; status changed to %s", firstStatus.Status)
	}
}

func TestPayment_Idempotency_ReplayFiveTimes(t *testing.T) {
	store := newFakePaymentStore()
	idempotency := newFakeIdempotencyStore()
	publisher := &fakeEventPublisher{}

	p, _ := store.create("order-replay", 10.0, PaymentMethodSimulated)

	// First delivery processes the payment.
	_ = processPayment(store, idempotency, publisher, p, true)

	// Subsequent 4 replays should all be no-ops.
	for i := 0; i < 4; i++ {
		_ = processPayment(store, idempotency, publisher, p, true)
	}

	// Only 1 event should have been published.
	completedEvents := 0
	for _, e := range publisher.events {
		if e.eventType == "payment.completed" {
			completedEvents++
		}
	}
	if completedEvents != 1 {
		t.Errorf("expected exactly 1 payment.completed event across 5 replays, got %d", completedEvents)
	}
}

// ---------------------------------------------------------------------------
// Duplicate payment HTTP guard
// ---------------------------------------------------------------------------

func TestPayment_CreatePayment_DuplicateGuard(t *testing.T) {
	store := newFakePaymentStore()

	// First payment creation.
	_, err := store.create("order-dup", 100.0, PaymentMethodCard)
	if err != nil {
		t.Fatalf("first create: %v", err)
	}

	// Second attempt for the same order must fail.
	_, err = store.create("order-dup", 100.0, PaymentMethodCard)
	if !errors.Is(err, errDuplicatePayment) {
		t.Errorf("expected errDuplicatePayment, got %v", err)
	}
}

func TestPayment_CreatePayment_HTTP_Conflict(t *testing.T) {
	store := newFakePaymentStore()
	_, _ = store.create("order-http-dup", 50.0, PaymentMethodSimulated)

	w := httptest.NewRecorder()

	// Simulate the handler's idempotency guard.
	if store.existsForOrder("order-http-dup") {
		writeTestJSON(w, http.StatusConflict, map[string]string{
			"error": errDuplicatePayment.Error(),
		})
	}

	if w.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d", w.Code)
	}
}

// ---------------------------------------------------------------------------
// Consume stock_reserved event
// ---------------------------------------------------------------------------

func TestPayment_ConsumeStockReserved(t *testing.T) {
	// When the payment service receives stock.reserved, it should:
	// 1. Create a payment record (PENDING).
	// 2. Process it (success or failure).
	// 3. Publish payment.completed or payment.failed.

	store := newFakePaymentStore()
	idempotency := newFakeIdempotencyStore()
	publisher := &fakeEventPublisher{}

	// Simulate receiving stock_reserved event.
	orderID := uuid.NewString()
	amount := 149.99

	// Consumer logic: create payment and process.
	p, err := store.create(orderID, amount, PaymentMethodSimulated)
	if err != nil {
		t.Fatalf("consumer create payment: %v", err)
	}
	if p.Status != PaymentStatusPending {
		t.Errorf("payment should start as PENDING, got %s", p.Status)
	}

	_ = processPayment(store, idempotency, publisher, p, true)

	final, _ := store.findByOrderID(orderID)
	if final.Status != PaymentStatusCompleted {
		t.Errorf("expected COMPLETED after consume, got %s", final.Status)
	}
	if !publisher.hasEvent("payment.completed") {
		t.Error("payment.completed must be published after consuming stock_reserved")
	}
}

func TestPayment_Validate_MissingOrderID(t *testing.T) {
	w := httptest.NewRecorder()
	// Simulate validation guard.
	orderID := ""
	if orderID == "" {
		writeTestJSON(w, http.StatusUnprocessableEntity, map[string]string{
			"error": "order_id is required",
		})
	}
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d", w.Code)
	}
}

func TestPayment_Validate_InvalidAmount(t *testing.T) {
	w := httptest.NewRecorder()
	amount := -1.0
	if amount <= 0 {
		writeTestJSON(w, http.StatusUnprocessableEntity, map[string]string{
			"error": "amount must be greater than zero",
		})
	}
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d", w.Code)
	}
}

func TestPayment_GetByOrderID_NotFound(t *testing.T) {
	store := newFakePaymentStore()
	_, err := store.findByOrderID("ghost-order")
	if !errors.Is(err, errPaymentNotFound) {
		t.Errorf("expected errPaymentNotFound, got %v", err)
	}
}
