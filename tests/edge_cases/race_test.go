package edge_cases_test

// Edge case tests:
//   1. 10 concurrent orders for 1 item — only 1 succeeds (stock=1).
//   2. Duplicate event replay — idempotent processing (no double side-effects).
//   3. Order for a deleted product — handled gracefully.
//
// All tests use in-memory fakes; no external infrastructure required.
//
// Run:  go test ./tests/edge_cases/ -v -race -timeout 30s

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
)

// ---------------------------------------------------------------------------
// Domain types
// ---------------------------------------------------------------------------

type ecOrderStatus string

const (
	ecPending   ecOrderStatus = "PENDING"
	ecConfirmed ecOrderStatus = "CONFIRMED"
	ecCancelled ecOrderStatus = "CANCELLED"
	ecFailed    ecOrderStatus = "FAILED"
)

type ecOrder struct {
	ID     string
	UserID string
	Status ecOrderStatus
}

// ---------------------------------------------------------------------------
// Thread-safe product store with atomic stock operations
// ---------------------------------------------------------------------------

var (
	ecErrInsufficientStock = errors.New("insufficient stock")
	ecErrProductDeleted    = errors.New("product has been deleted")
	ecErrProductNotFound   = errors.New("product not found")
)

type ecProduct struct {
	mu      sync.Mutex
	id      string
	stock   int
	deleted bool
}

func newEcProduct(stock int) *ecProduct {
	return &ecProduct{id: uuid.NewString(), stock: stock}
}

// reserveOne atomically reserves 1 unit of stock.
// Returns ecErrInsufficientStock if none available, ecErrProductDeleted if deleted.
func (p *ecProduct) reserveOne() error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.deleted {
		return ecErrProductDeleted
	}
	if p.stock <= 0 {
		return ecErrInsufficientStock
	}
	p.stock--
	return nil
}

func (p *ecProduct) releaseOne() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stock++
}

func (p *ecProduct) delete() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.deleted = true
}

func (p *ecProduct) availableStock() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stock
}

// ---------------------------------------------------------------------------
// Order saga runner (simplified for edge-case purposes)
// ---------------------------------------------------------------------------

type ecOrderResult struct {
	orderID string
	success bool
	err     error
}

// placeOrder simulates the full saga for a single order concurrently.
// It reserves stock atomically, then "processes payment" (always succeeds in
// the race test to keep the focus on stock contention).
func placeOrder(product *ecProduct, userID string) ecOrderResult {
	orderID := uuid.NewString()

	if err := product.reserveOne(); err != nil {
		return ecOrderResult{orderID: orderID, success: false, err: err}
	}

	// Simulate tiny network/processing delay.
	time.Sleep(time.Duration(1+len(userID)%5) * time.Millisecond)

	return ecOrderResult{orderID: orderID, success: true}
}

// ---------------------------------------------------------------------------
// Test 1: 10 concurrent orders, only 1 item in stock → exactly 1 succeeds
// ---------------------------------------------------------------------------

func TestEdge_ConcurrentOrders_OnlyOneSucceeds(t *testing.T) {
	const concurrency = 10
	product := newEcProduct(1) // only 1 unit in stock

	results := make(chan ecOrderResult, concurrency)
	var wg sync.WaitGroup

	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			result := placeOrder(product, fmt.Sprintf("user-%d", idx))
			results <- result
		}(i)
	}

	wg.Wait()
	close(results)

	var successes, failures int
	for r := range results {
		if r.success {
			successes++
		} else {
			failures++
		}
	}

	if successes != 1 {
		t.Errorf("expected exactly 1 success for stock=1, got %d successes", successes)
	}
	if failures != concurrency-1 {
		t.Errorf("expected %d failures, got %d", concurrency-1, failures)
	}

	// Remaining stock should be 0 (1 reserved).
	if product.availableStock() != 0 {
		t.Errorf("expected 0 remaining stock, got %d", product.availableStock())
	}
}

// ---------------------------------------------------------------------------
// Test 2: 50 concurrent orders, 50 items in stock → all 50 succeed exactly
// ---------------------------------------------------------------------------

func TestEdge_ConcurrentOrders_AllSucceed(t *testing.T) {
	const concurrency = 50
	product := newEcProduct(concurrency)

	results := make(chan ecOrderResult, concurrency)
	var wg sync.WaitGroup

	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			results <- placeOrder(product, fmt.Sprintf("user-%d", idx))
		}(i)
	}

	wg.Wait()
	close(results)

	successes := 0
	for r := range results {
		if r.success {
			successes++
		}
	}

	if successes != concurrency {
		t.Errorf("expected %d successes, got %d", concurrency, successes)
	}
	if product.availableStock() != 0 {
		t.Errorf("expected 0 remaining stock, got %d", product.availableStock())
	}
}

// ---------------------------------------------------------------------------
// Test 3: 100 concurrent orders, 60 items → exactly 60 succeed
// ---------------------------------------------------------------------------

func TestEdge_ConcurrentOrders_PartialFill(t *testing.T) {
	const (
		concurrency = 100
		stockLevel  = 60
	)
	product := newEcProduct(stockLevel)

	var wg sync.WaitGroup
	var successCount int64

	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			r := placeOrder(product, fmt.Sprintf("user-%d", idx))
			if r.success {
				atomic.AddInt64(&successCount, 1)
			}
		}(i)
	}

	wg.Wait()

	if int(successCount) != stockLevel {
		t.Errorf("expected exactly %d successes (= stock level), got %d", stockLevel, successCount)
	}
}

// ---------------------------------------------------------------------------
// Test 4: Duplicate event replay — idempotent (no double reservation)
// ---------------------------------------------------------------------------

type ecIdempotencyStore struct {
	mu        sync.Mutex
	processed map[string]bool
}

func newEcIdempotencyStore() *ecIdempotencyStore {
	return &ecIdempotencyStore{processed: make(map[string]bool)}
}

// processOnce processes an event exactly once identified by eventID.
// Returns true if it was the first time, false if it was a duplicate.
func (s *ecIdempotencyStore) processOnce(eventID string, action func()) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.processed[eventID] {
		return false // duplicate — skip
	}
	s.processed[eventID] = true
	action()
	return true
}

func TestEdge_DuplicateEventReplay_Idempotent(t *testing.T) {
	const replayCount = 5

	product := newEcProduct(10)
	idempotency := newEcIdempotencyStore()

	eventID := uuid.NewString()
	var processedCount int64

	// Replay the same event 5 times (simulating AMQP redelivery).
	var wg sync.WaitGroup
	for i := 0; i < replayCount; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			processed := idempotency.processOnce(eventID, func() {
				// This is the real work — reserve stock.
				if err := product.reserveOne(); err == nil {
					atomic.AddInt64(&processedCount, 1)
				}
			})
			_ = processed
		}()
	}
	wg.Wait()

	if processedCount != 1 {
		t.Errorf("expected exactly 1 reservation across %d replays, got %d", replayCount, processedCount)
	}
	if product.availableStock() != 9 {
		t.Errorf("expected 9 remaining stock after 1 reservation, got %d", product.availableStock())
	}
}

// ---------------------------------------------------------------------------
// Test 5: Duplicate event replay, multiple distinct events — each processed once
// ---------------------------------------------------------------------------

func TestEdge_DuplicateEventReplay_MultipleEvents(t *testing.T) {
	const (
		uniqueEvents  = 10
		replayEach    = 5
		stockPerEvent = 1
	)

	product := newEcProduct(uniqueEvents * stockPerEvent)
	idempotency := newEcIdempotencyStore()

	var totalProcessed int64
	var wg sync.WaitGroup

	for e := 0; e < uniqueEvents; e++ {
		eventID := uuid.NewString()
		for r := 0; r < replayEach; r++ {
			wg.Add(1)
			go func(eid string) {
				defer wg.Done()
				idempotency.processOnce(eid, func() {
					if err := product.reserveOne(); err == nil {
						atomic.AddInt64(&totalProcessed, 1)
					}
				})
			}(eventID)
		}
	}
	wg.Wait()

	if int(totalProcessed) != uniqueEvents {
		t.Errorf("expected %d reservations (one per unique event), got %d", uniqueEvents, totalProcessed)
	}
}

// ---------------------------------------------------------------------------
// Test 6: Order for a deleted product — should be rejected cleanly
// ---------------------------------------------------------------------------

func TestEdge_OrderForDeletedProduct(t *testing.T) {
	product := newEcProduct(100)

	// Product is active — first order succeeds.
	result1 := placeOrder(product, "user-before-delete")
	if !result1.success {
		t.Fatalf("order before deletion should succeed, got: %v", result1.err)
	}

	// Delete the product.
	product.delete()

	// Subsequent orders must fail with ecErrProductDeleted.
	result2 := placeOrder(product, "user-after-delete")
	if result2.success {
		t.Error("order after product deletion should fail")
	}
	if !errors.Is(result2.err, ecErrProductDeleted) {
		t.Errorf("expected ecErrProductDeleted, got: %v", result2.err)
	}
}

// ---------------------------------------------------------------------------
// Test 7: Concurrent orders for deleted product — all fail
// ---------------------------------------------------------------------------

func TestEdge_ConcurrentOrders_DeletedProduct(t *testing.T) {
	product := newEcProduct(1000)
	product.delete()

	const concurrency = 20
	var wg sync.WaitGroup
	var successCount int64

	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			r := placeOrder(product, fmt.Sprintf("user-%d", idx))
			if r.success {
				atomic.AddInt64(&successCount, 1)
			}
		}(i)
	}
	wg.Wait()

	if successCount != 0 {
		t.Errorf("all orders for deleted product should fail, but %d succeeded", successCount)
	}
}

// ---------------------------------------------------------------------------
// Test 8: Stock release on cancellation restores available count
// ---------------------------------------------------------------------------

func TestEdge_StockReleasedOnCancellation(t *testing.T) {
	product := newEcProduct(3)

	// Reserve all 3 units.
	for i := 0; i < 3; i++ {
		if err := product.reserveOne(); err != nil {
			t.Fatalf("reserve %d: %v", i, err)
		}
	}

	if product.availableStock() != 0 {
		t.Fatalf("expected 0 available after full reservation, got %d", product.availableStock())
	}

	// Next order must fail (stock exhausted).
	if err := product.reserveOne(); !errors.Is(err, ecErrInsufficientStock) {
		t.Fatalf("expected insufficient stock, got: %v", err)
	}

	// Release 2 units (simulating 2 order cancellations).
	product.releaseOne()
	product.releaseOne()

	if product.availableStock() != 2 {
		t.Errorf("expected 2 available after 2 releases, got %d", product.availableStock())
	}

	// Now 2 orders can succeed.
	for i := 0; i < 2; i++ {
		if err := product.reserveOne(); err != nil {
			t.Errorf("reserve after release %d: %v", i, err)
		}
	}
	if product.availableStock() != 0 {
		t.Errorf("expected 0 after re-reserving, got %d", product.availableStock())
	}
}

// ---------------------------------------------------------------------------
// Test 9: Zero stock — all concurrent orders fail
// ---------------------------------------------------------------------------

func TestEdge_ZeroStock_AllOrdersFail(t *testing.T) {
	product := newEcProduct(0)

	const concurrency = 50
	var wg sync.WaitGroup
	var successCount int64

	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			r := placeOrder(product, fmt.Sprintf("user-%d", idx))
			if r.success {
				atomic.AddInt64(&successCount, 1)
			}
		}(i)
	}
	wg.Wait()

	if successCount != 0 {
		t.Errorf("zero stock: expected 0 successes, got %d", successCount)
	}
}

// ---------------------------------------------------------------------------
// Test 10: No negative stock — reserve cannot go below zero
// ---------------------------------------------------------------------------

func TestEdge_NoNegativeStock(t *testing.T) {
	product := newEcProduct(2)

	// Use up all stock.
	_ = product.reserveOne()
	_ = product.reserveOne()

	// Attempt 100 more concurrent reservations — none should succeed.
	var wg sync.WaitGroup
	var successCount int64

	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := product.reserveOne(); err == nil {
				atomic.AddInt64(&successCount, 1)
			}
		}()
	}
	wg.Wait()

	if successCount != 0 {
		t.Errorf("expected 0 successes (stock=0), got %d", successCount)
	}
	if product.availableStock() < 0 {
		t.Errorf("stock went negative: %d", product.availableStock())
	}
}
