package idempotency_test

// Idempotency tests: replay the same event N times and verify no duplicate
// side-effects (no double stock reservation, no double payment, no double
// order state transition).
//
// Run:  go test ./tests/idempotency/ -v -race -timeout 30s

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
)

// ---------------------------------------------------------------------------
// Generic idempotency store (backed by an in-memory map)
// ---------------------------------------------------------------------------

// IdempotencyStore tracks which event IDs have already been processed.
// It is safe for concurrent access.
type IdempotencyStore struct {
	mu   sync.Mutex
	keys map[string]processedRecord
}

type processedRecord struct {
	processedAt time.Time
	ttl         time.Duration
}

func NewIdempotencyStore() *IdempotencyStore {
	return &IdempotencyStore{keys: make(map[string]processedRecord)}
}

// IsProcessed returns true when the given key was previously marked as processed
// and the record has not expired.
func (s *IdempotencyStore) IsProcessed(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.keys[key]
	if !ok {
		return false
	}
	if rec.ttl > 0 && time.Since(rec.processedAt) > rec.ttl {
		delete(s.keys, key) // expired
		return false
	}
	return true
}

// MarkProcessed records the key as processed with an optional TTL (0 = no expiry).
func (s *IdempotencyStore) MarkProcessed(key string, ttl time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keys[key] = processedRecord{processedAt: time.Now(), ttl: ttl}
}

// Delete removes a key (used in test reset scenarios).
func (s *IdempotencyStore) Delete(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.keys, key)
}

// ProcessOnce executes fn exactly once for the given key.
// Returns true if fn was executed (first delivery), false on duplicate.
func (s *IdempotencyStore) ProcessOnce(key string, fn func()) bool {
	s.mu.Lock()
	if s.keys[key].processedAt != (time.Time{}) {
		s.mu.Unlock()
		return false
	}
	// Mark first — before running fn — to prevent races under concurrent replay.
	s.keys[key] = processedRecord{processedAt: time.Now()}
	s.mu.Unlock()

	fn()
	return true
}

// ---------------------------------------------------------------------------
// Stock reservation counter (side-effect under test)
// ---------------------------------------------------------------------------

type stockCounter struct {
	mu       sync.Mutex
	reserved int
	capacity int
}

func newStockCounter(capacity int) *stockCounter {
	return &stockCounter{capacity: capacity}
}

func (c *stockCounter) reserve() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.reserved >= c.capacity {
		return fmt.Errorf("insufficient stock: capacity=%d, reserved=%d", c.capacity, c.reserved)
	}
	c.reserved++
	return nil
}

func (c *stockCounter) getReserved() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.reserved
}

// ---------------------------------------------------------------------------
// Payment counter (side-effect under test)
// ---------------------------------------------------------------------------

type paymentCounter struct {
	mu    sync.Mutex
	count int
}

func (c *paymentCounter) increment() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.count++
}

func (c *paymentCounter) get() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.count
}

// ---------------------------------------------------------------------------
// Test 1: Same order.created event replayed 5x — stock reserved exactly once
// ---------------------------------------------------------------------------

func TestIdempotency_StockReservation_ReplayFiveTimes(t *testing.T) {
	idem := NewIdempotencyStore()
	stock := newStockCounter(10)

	eventID := uuid.NewString()
	orderID := uuid.NewString()

	const replayCount = 5

	for i := 0; i < replayCount; i++ {
		idem.ProcessOnce(fmt.Sprintf("stock:%s", eventID), func() {
			if err := stock.reserve(); err != nil {
				t.Errorf("replay %d: reserve failed: %v", i, err)
			}
		})
	}

	reserved := stock.getReserved()
	if reserved != 1 {
		t.Errorf("expected exactly 1 reservation after %d replays of order %s, got %d",
			replayCount, orderID, reserved)
	}
}

// ---------------------------------------------------------------------------
// Test 2: Same payment.completed event replayed 5x — payment recorded once
// ---------------------------------------------------------------------------

func TestIdempotency_PaymentProcessing_ReplayFiveTimes(t *testing.T) {
	idem := NewIdempotencyStore()
	payments := &paymentCounter{}

	eventID := uuid.NewString()

	const replayCount = 5

	for i := 0; i < replayCount; i++ {
		idem.ProcessOnce(fmt.Sprintf("payment:%s", eventID), func() {
			payments.increment()
		})
	}

	if count := payments.get(); count != 1 {
		t.Errorf("expected exactly 1 payment after %d replays, got %d", replayCount, count)
	}
}

// ---------------------------------------------------------------------------
// Test 3: Concurrent replays — exactly 1 side-effect under race conditions
// ---------------------------------------------------------------------------

func TestIdempotency_ConcurrentReplay_ExactlyOnce(t *testing.T) {
	idem := NewIdempotencyStore()

	var sideEffectCount int64
	eventID := uuid.NewString()

	const goroutines = 100
	var wg sync.WaitGroup

	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			idem.ProcessOnce(fmt.Sprintf("event:%s", eventID), func() {
				atomic.AddInt64(&sideEffectCount, 1)
			})
		}()
	}
	wg.Wait()

	if sideEffectCount != 1 {
		t.Errorf("expected exactly 1 side-effect across %d concurrent replays, got %d",
			goroutines, sideEffectCount)
	}
}

// ---------------------------------------------------------------------------
// Test 4: Multiple distinct events — each processed exactly once
// ---------------------------------------------------------------------------

func TestIdempotency_MultipleEvents_EachProcessedOnce(t *testing.T) {
	const (
		uniqueEvents = 20
		replayEach   = 5
	)

	idem := NewIdempotencyStore()
	stock := newStockCounter(uniqueEvents * 10) // plenty of capacity

	eventIDs := make([]string, uniqueEvents)
	for i := range eventIDs {
		eventIDs[i] = uuid.NewString()
	}

	var wg sync.WaitGroup
	for _, eid := range eventIDs {
		for r := 0; r < replayEach; r++ {
			wg.Add(1)
			go func(id string) {
				defer wg.Done()
				idem.ProcessOnce(fmt.Sprintf("stock:%s", id), func() {
					_ = stock.reserve()
				})
			}(eid)
		}
	}
	wg.Wait()

	expected := uniqueEvents
	got := stock.getReserved()
	if got != expected {
		t.Errorf("expected %d total reservations (%d events × 1 each), got %d",
			expected, uniqueEvents, got)
	}
}

// ---------------------------------------------------------------------------
// Test 5: Order state transition idempotency — transition applied once
// ---------------------------------------------------------------------------

type idempOrderStatus string

const (
	idempPending   idempOrderStatus = "PENDING"
	idempConfirmed idempOrderStatus = "CONFIRMED"
)

type idempOrder struct {
	mu         sync.Mutex
	id         string
	status     idempOrderStatus
	transitions int
}

func newIdempOrder() *idempOrder {
	return &idempOrder{id: uuid.NewString(), status: idempPending}
}

func (o *idempOrder) transitionToConfirmed() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.status != idempPending {
		return false // already transitioned — idempotent noop
	}
	o.status = idempConfirmed
	o.transitions++
	return true
}

func (o *idempOrder) getTransitions() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.transitions
}

func TestIdempotency_OrderTransition_AppliedOnce(t *testing.T) {
	order := newIdempOrder()
	idem := NewIdempotencyStore()

	eventID := uuid.NewString()
	const replayCount = 5

	for i := 0; i < replayCount; i++ {
		idem.ProcessOnce(fmt.Sprintf("confirm:%s", eventID), func() {
			order.transitionToConfirmed()
		})
	}

	if order.getTransitions() != 1 {
		t.Errorf("expected 1 transition, got %d", order.getTransitions())
	}
	if order.status != idempConfirmed {
		t.Errorf("expected CONFIRMED, got %s", order.status)
	}
}

// ---------------------------------------------------------------------------
// Test 6: Concurrent order state transitions — safe under contention
// ---------------------------------------------------------------------------

func TestIdempotency_ConcurrentOrderTransition(t *testing.T) {
	order := newIdempOrder()

	const goroutines = 50
	var wg sync.WaitGroup

	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			order.transitionToConfirmed()
		}()
	}
	wg.Wait()

	if order.getTransitions() != 1 {
		t.Errorf("expected exactly 1 transition, got %d", order.getTransitions())
	}
}

// ---------------------------------------------------------------------------
// Test 7: TTL-based idempotency — key expires and allows re-processing
// ---------------------------------------------------------------------------

func TestIdempotency_TTL_Expiry_AllowsReprocessing(t *testing.T) {
	idem := NewIdempotencyStore()
	stock := newStockCounter(100)

	key := "stock:" + uuid.NewString()

	// First processing — should reserve 1.
	idem.MarkProcessed(key, 50*time.Millisecond) // very short TTL for testing
	// Simulate the reserve that would have happened.
	_ = stock.reserve()

	// Wait for TTL to expire.
	time.Sleep(100 * time.Millisecond)

	// After expiry, IsProcessed should return false.
	if idem.IsProcessed(key) {
		t.Error("expected key to be expired after TTL")
	}

	// A new delivery after expiry should be processed again.
	processed := idem.ProcessOnce(key, func() {
		_ = stock.reserve()
	})
	if !processed {
		t.Error("expected re-processing after TTL expiry")
	}

	// Total reservations = 2 (first + after expiry).
	if stock.getReserved() != 2 {
		t.Errorf("expected 2 reservations, got %d", stock.getReserved())
	}
}

// ---------------------------------------------------------------------------
// Test 8: Delete + re-process — manual idempotency reset
// ---------------------------------------------------------------------------

func TestIdempotency_ManualReset_AllowsReprocessing(t *testing.T) {
	idem := NewIdempotencyStore()
	payments := &paymentCounter{}

	key := "payment:" + uuid.NewString()

	// First processing.
	idem.ProcessOnce(key, func() { payments.increment() })
	if payments.get() != 1 {
		t.Fatalf("expected 1 payment, got %d", payments.get())
	}

	// Duplicate — should be skipped.
	idem.ProcessOnce(key, func() { payments.increment() })
	if payments.get() != 1 {
		t.Fatalf("expected still 1 payment after replay, got %d", payments.get())
	}

	// Admin manually deletes the idempotency key (e.g. to force retry).
	idem.Delete(key)

	// Re-processing should succeed now.
	idem.ProcessOnce(key, func() { payments.increment() })
	if payments.get() != 2 {
		t.Errorf("expected 2 payments after manual reset, got %d", payments.get())
	}
}

// ---------------------------------------------------------------------------
// Test 9: High-volume idempotency — 1000 events, each replayed 10x
// ---------------------------------------------------------------------------

func TestIdempotency_HighVolume(t *testing.T) {
	const (
		uniqueEvents = 1000
		replayEach   = 10
	)

	idem := NewIdempotencyStore()
	var totalSideEffects int64

	eventIDs := make([]string, uniqueEvents)
	for i := range eventIDs {
		eventIDs[i] = uuid.NewString()
	}

	var wg sync.WaitGroup
	for _, eid := range eventIDs {
		for r := 0; r < replayEach; r++ {
			wg.Add(1)
			go func(id string) {
				defer wg.Done()
				idem.ProcessOnce(fmt.Sprintf("event:%s", id), func() {
					atomic.AddInt64(&totalSideEffects, 1)
				})
			}(eid)
		}
	}
	wg.Wait()

	if int(totalSideEffects) != uniqueEvents {
		t.Errorf("high-volume: expected %d side effects, got %d", uniqueEvents, totalSideEffects)
	}
}

// ---------------------------------------------------------------------------
// Test 10: Cross-domain idempotency — same event ID in different namespaces
// ---------------------------------------------------------------------------

func TestIdempotency_CrossDomain_Namespaced(t *testing.T) {
	idem := NewIdempotencyStore()

	sharedID := uuid.NewString()

	var stockEffect, paymentEffect int64

	// Same raw event ID but different namespaces — both should process.
	idem.ProcessOnce(fmt.Sprintf("stock:%s", sharedID), func() {
		atomic.AddInt64(&stockEffect, 1)
	})
	idem.ProcessOnce(fmt.Sprintf("payment:%s", sharedID), func() {
		atomic.AddInt64(&paymentEffect, 1)
	})

	// Replay both — should be no-ops.
	idem.ProcessOnce(fmt.Sprintf("stock:%s", sharedID), func() {
		atomic.AddInt64(&stockEffect, 1)
	})
	idem.ProcessOnce(fmt.Sprintf("payment:%s", sharedID), func() {
		atomic.AddInt64(&paymentEffect, 1)
	})

	if stockEffect != 1 {
		t.Errorf("expected 1 stock side-effect, got %d", stockEffect)
	}
	if paymentEffect != 1 {
		t.Errorf("expected 1 payment side-effect, got %d", paymentEffect)
	}
}

// ---------------------------------------------------------------------------
// Test 11: Context-aware processing — cancelled context prevents processing
// ---------------------------------------------------------------------------

func TestIdempotency_ContextCancelled_Skipped(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel immediately

	idem := NewIdempotencyStore()
	var processed int64

	key := "event:" + uuid.NewString()

	// Simulate a consumer that checks context before processing.
	processWithCtx := func(ctx context.Context, key string, fn func()) bool {
		if ctx.Err() != nil {
			return false
		}
		return idem.ProcessOnce(key, fn)
	}

	processWithCtx(ctx, key, func() {
		atomic.AddInt64(&processed, 1)
	})

	if processed != 0 {
		t.Errorf("cancelled context should prevent processing, but got %d side effects", processed)
	}
}
