package middleware_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// In-memory fake that replicates IdempotencyMiddleware behaviour without Redis.
// ---------------------------------------------------------------------------

type idempotencyEntry struct {
	recordedAt time.Time
	ttl        time.Duration
}

type fakeIdempotency struct {
	mu      sync.Mutex
	store   map[string]idempotencyEntry
}

func newFakeIdempotency() *fakeIdempotency {
	return &fakeIdempotency{store: make(map[string]idempotencyEntry)}
}

// Check returns (true, nil) when the order has already been processed and
// the TTL has not yet expired.
func (m *fakeIdempotency) Check(_ context.Context, orderID string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.store[orderID]
	if !ok {
		return false, nil
	}
	if time.Since(e.recordedAt) > e.ttl {
		delete(m.store, orderID) // expired
		return false, nil
	}
	return true, nil
}

// Set marks an order as processed with a given TTL.
func (m *fakeIdempotency) Set(_ context.Context, orderID string, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.store[orderID] = idempotencyEntry{recordedAt: time.Now(), ttl: ttl}
	return nil
}

// checkAndSet atomically checks whether orderID is already recorded and, if
// not, records it with the given TTL. Returns true only for the single caller
// that transitions the key from absent to present — all concurrent callers
// that arrive while the lock is held get false.
func (m *fakeIdempotency) checkAndSet(_ context.Context, orderID string, ttl time.Duration) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e, ok := m.store[orderID]; ok {
		if time.Since(e.recordedAt) <= e.ttl {
			return false, nil // already recorded and not yet expired
		}
	}
	m.store[orderID] = idempotencyEntry{recordedAt: time.Now(), ttl: ttl}
	return true, nil
}

// Delete removes the idempotency key for an order.
func (m *fakeIdempotency) Delete(_ context.Context, orderID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.store, orderID)
	return nil
}

// ---------------------------------------------------------------------------
// Fake payment processor backed by the idempotency guard above.
// ---------------------------------------------------------------------------

type fakePaymentProcessor struct {
	idempotency *fakeIdempotency
	processed   int32 // number of payments actually processed
	ttl         time.Duration
}

func newFakePaymentProcessor(idempotency *fakeIdempotency, ttl time.Duration) *fakePaymentProcessor {
	return &fakePaymentProcessor{idempotency: idempotency, ttl: ttl}
}

// Process attempts to process payment for orderID.
// Returns (true, nil) on success, (false, nil) on duplicate skip.
//
// Concurrent safety: the idempotency store's mutex is held across the
// Check→Set transition via checkAndSet so that concurrent goroutines cannot
// both observe "not yet processed" before either writes the key.
func (p *fakePaymentProcessor) Process(ctx context.Context, orderID string) (processed bool, err error) {
	// checkAndSet is atomic under the store's mutex: returns true only for the
	// single goroutine that wins the race from "not set" → "set".
	won, err := p.idempotency.checkAndSet(ctx, orderID, p.ttl)
	if err != nil {
		return false, err
	}
	if !won {
		return false, nil // duplicate — skip
	}

	atomic.AddInt32(&p.processed, 1)
	return true, nil
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

const defaultTTL = 24 * time.Hour

func TestFirstPayment_Processed(t *testing.T) {
	// Arrange
	idem := newFakeIdempotency()
	proc := newFakePaymentProcessor(idem, defaultTTL)
	ctx := context.Background()

	// Act
	ok, err := proc.Process(ctx, "order-001")

	// Assert
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !ok {
		t.Error("expected first payment to be processed")
	}
	if proc.processed != 1 {
		t.Errorf("expected 1 processed payment, got %d", proc.processed)
	}
}

func TestDuplicatePayment_Skipped(t *testing.T) {
	// Arrange
	idem := newFakeIdempotency()
	proc := newFakePaymentProcessor(idem, defaultTTL)
	ctx := context.Background()

	// Act — process twice for the same order.
	first, _ := proc.Process(ctx, "order-002")
	second, _ := proc.Process(ctx, "order-002")

	// Assert
	if !first {
		t.Error("expected first payment to be processed")
	}
	if second {
		t.Error("expected duplicate payment to be skipped")
	}
	if proc.processed != 1 {
		t.Errorf("expected exactly 1 payment processed, got %d", proc.processed)
	}
}

func TestConcurrent5Payments_Only1Processed(t *testing.T) {
	// Arrange
	idem := newFakeIdempotency()
	proc := newFakePaymentProcessor(idem, defaultTTL)
	ctx := context.Background()

	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = proc.Process(ctx, "order-concurrent")
		}()
	}
	wg.Wait()

	// Assert — exactly one goroutine wins the race.
	if proc.processed != 1 {
		t.Errorf("expected exactly 1 payment processed across 5 concurrent attempts, got %d", proc.processed)
	}
}

func TestTTLExpiry_CanProcessAgain(t *testing.T) {
	// Arrange — use a very short TTL so the key expires quickly.
	idem := newFakeIdempotency()
	shortTTL := 5 * time.Millisecond
	proc := newFakePaymentProcessor(idem, shortTTL)
	ctx := context.Background()

	// Act — first processing.
	first, _ := proc.Process(ctx, "order-003")
	if !first {
		t.Fatal("expected first payment to be processed")
	}

	// Wait for the TTL to expire.
	time.Sleep(10 * time.Millisecond)

	// Act — process again after TTL expiry; should be allowed.
	second, err := proc.Process(ctx, "order-003")

	// Assert
	if err != nil {
		t.Fatalf("unexpected error after TTL expiry: %v", err)
	}
	if !second {
		t.Error("expected payment to be processed again after TTL expiry")
	}
	if proc.processed != 2 {
		t.Errorf("expected 2 payments processed total, got %d", proc.processed)
	}
}

func TestDifferentOrders_BothProcessed(t *testing.T) {
	// Arrange
	idem := newFakeIdempotency()
	proc := newFakePaymentProcessor(idem, defaultTTL)
	ctx := context.Background()

	// Act
	ok1, _ := proc.Process(ctx, "order-A")
	ok2, _ := proc.Process(ctx, "order-B")

	// Assert — different order IDs must be processed independently.
	if !ok1 {
		t.Error("expected order-A to be processed")
	}
	if !ok2 {
		t.Error("expected order-B to be processed")
	}
	if proc.processed != 2 {
		t.Errorf("expected 2 payments processed, got %d", proc.processed)
	}
}
