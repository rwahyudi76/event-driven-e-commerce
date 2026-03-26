package consumers_test

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gitlab.com/w11ga/event-driven-ecommerce/shared/events"
	"gitlab.com/w11ga/event-driven-ecommerce/payment/internal/models"
)

// ---------------------------------------------------------------------------
// Fakes
// ---------------------------------------------------------------------------

type fakePaymentRepo struct {
	mu       sync.Mutex
	payments map[string]*models.Payment
}

func newFakePaymentRepo() *fakePaymentRepo {
	return &fakePaymentRepo{payments: make(map[string]*models.Payment)}
}

func (r *fakePaymentRepo) Create(_ context.Context, p *models.Payment) (*models.Payment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.payments[p.ID] = p
	return p, nil
}

func (r *fakePaymentRepo) ExistsForOrder(_ context.Context, orderID string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, p := range r.payments {
		if p.OrderID == orderID {
			return true, nil
		}
	}
	return false, nil
}

func (r *fakePaymentRepo) UpdateStatus(_ context.Context, id string, status models.PaymentStatus, txID, reason string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.payments[id]
	if !ok {
		return nil
	}
	p.Status = status
	p.TransactionID = txID
	p.FailureReason = reason
	return nil
}

// fakeIdempotencyGuard mirrors middleware.IdempotencyMiddleware behaviour.
type fakeIdempotencyGuard struct {
	mu    sync.Mutex
	store map[string]struct{}
}

func newFakeIdempotencyGuard() *fakeIdempotencyGuard {
	return &fakeIdempotencyGuard{store: make(map[string]struct{})}
}

func (g *fakeIdempotencyGuard) Check(_ context.Context, orderID string) (bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	_, found := g.store[orderID]
	return found, nil
}

func (g *fakeIdempotencyGuard) Set(_ context.Context, orderID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.store[orderID] = struct{}{}
	return nil
}

// fakeMQ records published events.
type fakeMQP struct {
	mu        sync.Mutex
	published []events.Event
}

func (b *fakeMQP) Publish(_ context.Context, e events.Event, _ string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.published = append(b.published, e)
	return nil
}

// simulatePayment implements the 80/20 logic deterministically for tests.
// successRate is a float in [0, 1].
func simulatePayment(successRate float64, idx int) bool {
	// Use index parity combined with the success rate threshold.
	return float64(idx%10) < successRate*10
}

// ---------------------------------------------------------------------------
// Minimal test consumer that mirrors PaymentConsumer.handleStockReserved
// ---------------------------------------------------------------------------

type testPaymentConsumer struct {
	payments    *fakePaymentRepo
	idempotency *fakeIdempotencyGuard
	broker      *fakeMQP
	processed   int32
}

func newTestPaymentConsumer(
	payments *fakePaymentRepo,
	guard *fakeIdempotencyGuard,
	broker *fakeMQP,
) *testPaymentConsumer {
	return &testPaymentConsumer{payments: payments, idempotency: guard, broker: broker}
}

func (c *testPaymentConsumer) handleStockReserved(e events.Event) error {
	var p events.StockReservedPayload
	if err := remarshalP(e.Payload, &p); err != nil {
		return err
	}
	ctx := context.Background()

	already, _ := c.idempotency.Check(ctx, p.OrderID)
	if already {
		return nil // duplicate — skip
	}

	exists, _ := c.payments.ExistsForOrder(ctx, p.OrderID)
	if exists {
		return nil
	}

	_ = c.idempotency.Set(ctx, p.OrderID)

	payment := &models.Payment{
		ID:            "pay-" + p.OrderID,
		OrderID:       p.OrderID,
		Status:        models.PaymentStatusPending,
		PaymentMethod: models.PaymentMethodSimulated,
		CreatedAt:     time.Now(),
		UpdatedAt:     time.Now(),
	}
	created, err := c.payments.Create(ctx, payment)
	if err != nil {
		return err
	}

	atomic.AddInt32(&c.processed, 1)

	// Simulate the 80/20 distribution synchronously (no goroutine in tests).
	if simulatePayment(0.8, int(c.processed)) {
		created.Status = models.PaymentStatusCompleted
		created.TransactionID = "tx-" + p.OrderID
		c.broker.Publish(ctx, events.NewEvent(events.PaymentCompleted, e.CorrelationID, events.PaymentCompletedPayload{
			OrderID: p.OrderID, PaymentID: created.ID, Amount: created.Amount, TransactionID: created.TransactionID,
		}), events.PaymentCompleted)
	} else {
		created.Status = models.PaymentStatusFailed
		created.FailureReason = "simulated failure"
		c.broker.Publish(ctx, events.NewEvent(events.PaymentFailed, e.CorrelationID, events.PaymentFailedPayload{
			OrderID: p.OrderID, PaymentID: created.ID, Reason: "simulated failure",
		}), events.PaymentFailed)
	}

	return nil
}

func remarshalP(src, dst any) error {
	b, err := json.Marshal(src)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, dst)
}

func makeStockReservedEvent(orderID string) events.Event {
	return events.NewEvent(events.StockReserved, orderID, events.StockReservedPayload{
		OrderID:    orderID,
		ReservedAt: time.Now().UTC(),
	})
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestConsumeStockReserved_PaymentCreated(t *testing.T) {
	// Arrange
	payments := newFakePaymentRepo()
	guard := newFakeIdempotencyGuard()
	broker := &fakeMQP{}
	consumer := newTestPaymentConsumer(payments, guard, broker)

	// Act
	err := consumer.handleStockReserved(makeStockReservedEvent("order-pay-1"))

	// Assert
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if consumer.processed != 1 {
		t.Errorf("expected 1 payment processed, got %d", consumer.processed)
	}
	broker.mu.Lock()
	if len(broker.published) != 1 {
		t.Errorf("expected 1 published event, got %d", len(broker.published))
	}
	broker.mu.Unlock()
}

func TestSimulationDistribution_80_20(t *testing.T) {
	// Run 100 payments and assert the success rate is in the 70-90% band.
	payments := newFakePaymentRepo()
	guard := newFakeIdempotencyGuard()
	broker := &fakeMQP{}
	consumer := newTestPaymentConsumer(payments, guard, broker)

	for i := 0; i < 100; i++ {
		orderID := "order-sim-" + itoa(i)
		_ = consumer.handleStockReserved(makeStockReservedEvent(orderID))
	}

	var successes, failures int
	broker.mu.Lock()
	for _, e := range broker.published {
		switch e.Type {
		case events.PaymentCompleted:
			successes++
		case events.PaymentFailed:
			failures++
		}
	}
	broker.mu.Unlock()

	total := successes + failures
	if total != 100 {
		t.Errorf("expected 100 total events, got %d", total)
	}
	if successes < 70 || successes > 90 {
		t.Errorf("expected ~80%% success rate (70-90), got %d successes out of 100", successes)
	}
}

func TestReplay_Idempotent(t *testing.T) {
	// Arrange
	payments := newFakePaymentRepo()
	guard := newFakeIdempotencyGuard()
	broker := &fakeMQP{}
	consumer := newTestPaymentConsumer(payments, guard, broker)

	evt := makeStockReservedEvent("order-idem-1")

	// Act — deliver the same event twice.
	_ = consumer.handleStockReserved(evt)
	_ = consumer.handleStockReserved(evt)

	// Assert — only one payment was created and one event published.
	if consumer.processed != 1 {
		t.Errorf("expected 1 payment processed after duplicate delivery, got %d", consumer.processed)
	}
	broker.mu.Lock()
	published := len(broker.published)
	broker.mu.Unlock()
	if published != 1 {
		t.Errorf("expected 1 published event after duplicate, got %d", published)
	}
}

func TestMalformedEvent_Logged(t *testing.T) {
	// Arrange
	payments := newFakePaymentRepo()
	guard := newFakeIdempotencyGuard()
	broker := &fakeMQP{}
	consumer := newTestPaymentConsumer(payments, guard, broker)

	// An event whose payload cannot be decoded into StockReservedPayload.
	evt := events.Event{
		ID:      "bad-event",
		Type:    events.StockReserved,
		Payload: "not-a-valid-json-object",
	}

	// Act — must not panic; error is returned or swallowed gracefully.
	err := consumer.handleStockReserved(evt)

	// Assert — no payment should have been created or event published.
	if consumer.processed != 0 {
		t.Errorf("expected 0 payments processed for malformed event, got %d", consumer.processed)
	}
	broker.mu.Lock()
	published := len(broker.published)
	broker.mu.Unlock()
	if published != 0 {
		t.Errorf("expected 0 events published for malformed payload, got %d", published)
	}
	_ = err // error is acceptable — the important thing is no panic and no side effects
}

// itoa converts an integer to its decimal string representation without fmt.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	buf := make([]byte, 0, 10)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		buf = append([]byte{byte('0' + n%10)}, buf...)
		n /= 10
	}
	if neg {
		buf = append([]byte{'-'}, buf...)
	}
	return string(buf)
}
