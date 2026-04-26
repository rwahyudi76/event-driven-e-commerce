package consumers_test

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"gitlab.com/w11ga/event-driven-ecommerce/payment/internal/models"
	"gitlab.com/w11ga/event-driven-ecommerce/payment/internal/psp"
	"gitlab.com/w11ga/event-driven-ecommerce/payment/internal/repository"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/events"
)

// ---------------------------------------------------------------------------
// Fakes — implement repository.PaymentRepository
// ---------------------------------------------------------------------------

// fakePaymentRepo is an in-memory implementation of repository.PaymentRepository.
var _ repository.PaymentRepository = (*fakePaymentRepo)(nil)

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
	clone := *p
	r.payments[p.ID] = &clone
	return &clone, nil
}

func (r *fakePaymentRepo) FindByOrderID(_ context.Context, orderID string) (*models.Payment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, p := range r.payments {
		if p.OrderID == orderID {
			clone := *p
			return &clone, nil
		}
	}
	return nil, models.ErrPaymentNotFound
}

func (r *fakePaymentRepo) UpdateStatus(
	_ context.Context,
	id string,
	status models.PaymentStatus,
	txID, reason string,
) (*models.Payment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.payments[id]
	if !ok {
		return nil, models.ErrPaymentNotFound
	}
	p.Status = status
	p.TransactionID = txID
	p.FailureReason = reason
	clone := *p
	return &clone, nil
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

// ---------------------------------------------------------------------------
// Fakes — implement consumers.IdempotencyGuard
// ---------------------------------------------------------------------------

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

// ---------------------------------------------------------------------------
// Fakes — PSP + broker
// ---------------------------------------------------------------------------

// fakePSP is a deterministic PSP implementation for tests.
// successRate is a float in [0, 1]: values below it produce success.
type fakePSP struct {
	successRate float64
	callCount   int32
}

func newFakePSP(successRate float64) *fakePSP { return &fakePSP{successRate: successRate} }

func (f *fakePSP) Charge(_ context.Context, req psp.ChargeRequest) (*psp.ChargeResult, error) {
	idx := int(atomic.AddInt32(&f.callCount, 1))
	if float64(idx%10) < f.successRate*10 {
		return &psp.ChargeResult{
			TransactionID: "tx-" + req.PaymentID,
			GatewayRef:    "ref-" + req.OrderID,
			ChargedAt:     time.Now().UTC(),
		}, nil
	}
	return nil, &psp.ChargeError{Code: "simulated_decline", Message: "simulated gateway decline"}
}

// fakeMQPublisher records published events.
type fakeMQPublisher struct {
	mu        sync.Mutex
	published []events.Event
}

func (b *fakeMQPublisher) Publish(_ context.Context, e events.Event, _ string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.published = append(b.published, e)
	return nil
}

func (b *fakeMQPublisher) events() []events.Event {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]events.Event, len(b.published))
	copy(out, b.published)
	return out
}

// ---------------------------------------------------------------------------
// Minimal test consumer — mirrors PaymentConsumer.handleStockReserved without
// the goroutine so tests remain synchronous.
// ---------------------------------------------------------------------------

type testPaymentConsumer struct {
	payments    *fakePaymentRepo
	idempotency *fakeIdempotencyGuard
	provider    *fakePSP
	publisher   *fakeMQPublisher
	processed   int32
}

func newTestConsumer(
	payments *fakePaymentRepo,
	guard *fakeIdempotencyGuard,
	provider *fakePSP,
	publisher *fakeMQPublisher,
) *testPaymentConsumer {
	return &testPaymentConsumer{
		payments:    payments,
		idempotency: guard,
		provider:    provider,
		publisher:   publisher,
	}
}

// handle mirrors the real handleStockReserved but runs the PSP call
// synchronously so tests do not need sleeps or WaitGroups.
func (c *testPaymentConsumer) handle(ctx context.Context, e events.Event) error {
	var p events.StockReservedPayload
	if err := remarshalP(e.Payload, &p); err != nil {
		return err
	}

	already, _ := c.idempotency.Check(ctx, p.OrderID)
	if already {
		return nil
	}

	exists, _ := c.payments.ExistsForOrder(ctx, p.OrderID)
	if exists {
		return nil
	}

	_ = c.idempotency.Set(ctx, p.OrderID)

	payment := &models.Payment{
		ID:            uuid.NewString(),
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

	// Synchronous PSP call — no goroutine in tests.
	result, chargeErr := c.provider.Charge(ctx, psp.ChargeRequest{
		PaymentID: created.ID,
		OrderID:   created.OrderID,
		Amount:    created.Amount,
	})

	if chargeErr != nil {
		reason := chargeErr.Error()
		c.payments.UpdateStatus(ctx, created.ID, models.PaymentStatusFailed, "", reason) //nolint:errcheck
		c.publisher.Publish(ctx, events.NewEvent(events.PaymentFailed, e.CorrelationID, events.PaymentFailedPayload{ //nolint:errcheck
			OrderID: p.OrderID, PaymentID: created.ID, Reason: reason,
		}), events.PaymentFailed)
		return nil
	}

	c.payments.UpdateStatus(ctx, created.ID, models.PaymentStatusCompleted, result.TransactionID, "") //nolint:errcheck
	c.publisher.Publish(ctx, events.NewEvent(events.PaymentCompleted, e.CorrelationID, events.PaymentCompletedPayload{ //nolint:errcheck
		OrderID: p.OrderID, PaymentID: created.ID, Amount: created.Amount, TransactionID: result.TransactionID,
	}), events.PaymentCompleted)

	return nil
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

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
	payments := newFakePaymentRepo()
	guard := newFakeIdempotencyGuard()
	publisher := &fakeMQPublisher{}
	provider := newFakePSP(1.0) // always succeed
	consumer := newTestConsumer(payments, guard, provider, publisher)

	err := consumer.handle(context.Background(), makeStockReservedEvent("order-pay-1"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if consumer.processed != 1 {
		t.Errorf("expected 1 payment processed, got %d", consumer.processed)
	}

	published := publisher.events()
	if len(published) != 1 {
		t.Fatalf("expected 1 published event, got %d", len(published))
	}
	if published[0].Type != events.PaymentCompleted {
		t.Errorf("expected event type %q, got %q", events.PaymentCompleted, published[0].Type)
	}
}

func TestConsumeStockReserved_PaymentFailed(t *testing.T) {
	payments := newFakePaymentRepo()
	guard := newFakeIdempotencyGuard()
	publisher := &fakeMQPublisher{}
	provider := newFakePSP(0.0) // always fail
	consumer := newTestConsumer(payments, guard, provider, publisher)

	err := consumer.handle(context.Background(), makeStockReservedEvent("order-fail-1"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	published := publisher.events()
	if len(published) != 1 {
		t.Fatalf("expected 1 published event, got %d", len(published))
	}
	if published[0].Type != events.PaymentFailed {
		t.Errorf("expected event type %q, got %q", events.PaymentFailed, published[0].Type)
	}
}

func TestSimulationDistribution_80_20(t *testing.T) {
	payments := newFakePaymentRepo()
	guard := newFakeIdempotencyGuard()
	publisher := &fakeMQPublisher{}
	provider := newFakePSP(0.8) // 80/20
	consumer := newTestConsumer(payments, guard, provider, publisher)

	for i := 0; i < 100; i++ {
		orderID := "order-sim-" + itoa(i)
		_ = consumer.handle(context.Background(), makeStockReservedEvent(orderID))
	}

	var successes, failures int
	for _, e := range publisher.events() {
		switch e.Type {
		case events.PaymentCompleted:
			successes++
		case events.PaymentFailed:
			failures++
		}
	}

	total := successes + failures
	if total != 100 {
		t.Errorf("expected 100 total events, got %d", total)
	}
	if successes < 70 || successes > 90 {
		t.Errorf("expected ~80%% success rate (70-90), got %d successes out of 100", successes)
	}
}

func TestReplay_Idempotent(t *testing.T) {
	payments := newFakePaymentRepo()
	guard := newFakeIdempotencyGuard()
	publisher := &fakeMQPublisher{}
	provider := newFakePSP(1.0)
	consumer := newTestConsumer(payments, guard, provider, publisher)

	evt := makeStockReservedEvent("order-idem-1")

	_ = consumer.handle(context.Background(), evt)
	_ = consumer.handle(context.Background(), evt) // duplicate delivery

	if consumer.processed != 1 {
		t.Errorf("expected 1 payment processed after duplicate delivery, got %d", consumer.processed)
	}
	published := publisher.events()
	if len(published) != 1 {
		t.Errorf("expected 1 published event after duplicate, got %d", len(published))
	}
}

func TestMalformedEvent_ReturnsError(t *testing.T) {
	payments := newFakePaymentRepo()
	guard := newFakeIdempotencyGuard()
	publisher := &fakeMQPublisher{}
	provider := newFakePSP(1.0)
	consumer := newTestConsumer(payments, guard, provider, publisher)

	// A payload that cannot be decoded into StockReservedPayload via remarshal.
	evt := events.Event{
		ID:      "bad-event",
		Type:    events.StockReserved,
		Payload: 42, // integer: marshals fine but Unmarshal into struct fails
	}

	err := consumer.handle(context.Background(), evt)
	// The malformed-payload branch returns an error so the broker nacks to DLQ.
	if err == nil {
		t.Error("expected an error for a malformed payload, got nil")
	}
	if consumer.processed != 0 {
		t.Errorf("expected 0 payments processed for malformed event, got %d", consumer.processed)
	}
	if len(publisher.events()) != 0 {
		t.Errorf("expected 0 events published for malformed payload, got %d", len(publisher.events()))
	}
}

func TestDBGuard_SkipsWhenPaymentExists(t *testing.T) {
	payments := newFakePaymentRepo()
	guard := newFakeIdempotencyGuard()
	publisher := &fakeMQPublisher{}
	provider := newFakePSP(1.0)
	consumer := newTestConsumer(payments, guard, provider, publisher)

	// Seed an existing payment directly in the repo.
	existing := &models.Payment{
		ID:      uuid.NewString(),
		OrderID: "order-db-guard",
		Status:  models.PaymentStatusCompleted,
	}
	payments.mu.Lock()
	payments.payments[existing.ID] = existing
	payments.mu.Unlock()

	err := consumer.handle(context.Background(), makeStockReservedEvent("order-db-guard"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if consumer.processed != 0 {
		t.Errorf("expected 0 new payments (DB guard should skip), got %d", consumer.processed)
	}
	if len(publisher.events()) != 0 {
		t.Errorf("expected 0 events published (DB guard should skip), got %d", len(publisher.events()))
	}
}

// ---------------------------------------------------------------------------
// Utilities
// ---------------------------------------------------------------------------

// itoa converts an integer to its decimal string without fmt.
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
