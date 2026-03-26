package repository_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"gitlab.com/w11ga/event-driven-ecommerce/product/internal/models"
)

// ---------------------------------------------------------------------------
// In-memory fake inventory — replaces the real Postgres-backed ProductRepo
// so tests run without a database connection.
// ---------------------------------------------------------------------------

var errInsufficientStock = errors.New("insufficient stock")
var errProductNotFound   = errors.New("product not found")

type fakeProduct struct {
	id       string
	stock    int
	reserved int
}

// fakeBatchRepo implements the batch-reserve and batch-release logic
// using an in-memory map protected by a mutex.  It mirrors the
// transactional semantics: on any failure the whole batch is rolled back.
type fakeBatchRepo struct {
	mu       sync.Mutex
	products map[string]*fakeProduct
	logs     []inventoryLog
}

type inventoryLog struct {
	productID string
	change    int
	reason    string
	orderID   string
}

type batchReserveResult struct {
	ProductID string
	Quantity  int
	Success   bool
	Err       error
}

func newFakeBatchRepo() *fakeBatchRepo {
	return &fakeBatchRepo{products: make(map[string]*fakeProduct)}
}

func (r *fakeBatchRepo) seed(id string, stock int) {
	r.products[id] = &fakeProduct{id: id, stock: stock}
}

// BatchUpdateStock mirrors repository.ProductRepo.BatchUpdateStock:
// all-or-nothing — on any failure the entire operation rolls back.
func (r *fakeBatchRepo) BatchUpdateStock(
	_ context.Context,
	reservations []models.StockReservation,
) ([]batchReserveResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	results := make([]batchReserveResult, len(reservations))

	// Validate all items before mutating state.
	for i, res := range reservations {
		results[i] = batchReserveResult{ProductID: res.ProductID, Quantity: res.Quantity}

		if res.Quantity <= 0 {
			results[i].Err = errors.New("quantity must be > 0")
			return results, results[i].Err
		}

		p, ok := r.products[res.ProductID]
		if !ok {
			results[i].Err = errProductNotFound
			return results, nil // soft failure — caller checks results
		}

		if p.stock < res.Quantity {
			results[i].Err = errInsufficientStock
			return results, nil // soft failure
		}
	}

	// All checks passed — apply mutations.
	var newLogs []inventoryLog
	for i, res := range reservations {
		p := r.products[res.ProductID]
		p.stock -= res.Quantity
		p.reserved += res.Quantity
		results[i].Success = true
		newLogs = append(newLogs, inventoryLog{
			productID: res.ProductID,
			change:    -res.Quantity,
			reason:    models.ReasonReserve,
			orderID:   res.OrderID,
		})
	}
	r.logs = append(r.logs, newLogs...)
	return results, nil
}

// BatchReleaseStock mirrors repository.ProductRepo.BatchReleaseStock.
func (r *fakeBatchRepo) BatchReleaseStock(
	_ context.Context,
	reservations []models.StockReservation,
) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	for _, res := range reservations {
		p, ok := r.products[res.ProductID]
		if !ok {
			return errProductNotFound
		}
		p.stock += res.Quantity
		p.reserved -= res.Quantity
		r.logs = append(r.logs, inventoryLog{
			productID: res.ProductID,
			change:    res.Quantity,
			reason:    models.ReasonRelease,
			orderID:   res.OrderID,
		})
	}
	return nil
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestBatchReserve_AllSucceed(t *testing.T) {
	// Arrange
	repo := newFakeBatchRepo()
	repo.seed("prod-a", 10)
	repo.seed("prod-b", 5)

	reservations := []models.StockReservation{
		{ProductID: "prod-a", Quantity: 3, OrderID: "order-1"},
		{ProductID: "prod-b", Quantity: 2, OrderID: "order-1"},
	}

	// Act
	results, err := repo.BatchUpdateStock(context.Background(), reservations)

	// Assert
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, r := range results {
		if !r.Success {
			t.Errorf("expected success for product %s, got error: %v", r.ProductID, r.Err)
		}
	}
	if repo.products["prod-a"].stock != 7 {
		t.Errorf("prod-a stock: expected 7, got %d", repo.products["prod-a"].stock)
	}
	if repo.products["prod-b"].stock != 3 {
		t.Errorf("prod-b stock: expected 3, got %d", repo.products["prod-b"].stock)
	}
}

func TestBatchReserve_PartialFail_Rollback(t *testing.T) {
	// Arrange — prod-c has enough stock, prod-d does not.
	repo := newFakeBatchRepo()
	repo.seed("prod-c", 5)
	repo.seed("prod-d", 1)

	reservations := []models.StockReservation{
		{ProductID: "prod-d", Quantity: 10, OrderID: "order-2"}, // will fail
		{ProductID: "prod-c", Quantity: 2, OrderID: "order-2"},
	}

	// Act
	results, err := repo.BatchUpdateStock(context.Background(), reservations)

	// Assert — no hard error; results contain the failure
	if err != nil {
		t.Fatalf("unexpected hard error: %v", err)
	}
	if results[0].Success {
		t.Error("expected first item to fail due to insufficient stock")
	}
	if results[0].Err == nil {
		t.Error("expected non-nil error for failed reservation")
	}

	// No stock mutations should have occurred (rollback).
	if repo.products["prod-c"].stock != 5 {
		t.Errorf("prod-c should be unchanged after rollback, got stock=%d", repo.products["prod-c"].stock)
	}
	if repo.products["prod-d"].stock != 1 {
		t.Errorf("prod-d should be unchanged after rollback, got stock=%d", repo.products["prod-d"].stock)
	}
}

func TestBatchReserve_ZeroQuantity(t *testing.T) {
	// Arrange
	repo := newFakeBatchRepo()
	repo.seed("prod-e", 10)

	reservations := []models.StockReservation{
		{ProductID: "prod-e", Quantity: 0, OrderID: "order-3"},
	}

	// Act
	results, err := repo.BatchUpdateStock(context.Background(), reservations)

	// Assert — zero quantity is a hard validation error
	if err == nil && (len(results) == 0 || results[0].Success) {
		t.Error("expected failure for zero quantity reservation")
	}
}

func TestBatchReserve_NegativeQuantity(t *testing.T) {
	// Arrange
	repo := newFakeBatchRepo()
	repo.seed("prod-f", 10)

	reservations := []models.StockReservation{
		{ProductID: "prod-f", Quantity: -3, OrderID: "order-4"},
	}

	// Act
	results, err := repo.BatchUpdateStock(context.Background(), reservations)

	// Assert
	if err == nil && (len(results) == 0 || results[0].Success) {
		t.Error("expected failure for negative quantity reservation")
	}
}

func TestBatchReserve_NonExistentProduct(t *testing.T) {
	// Arrange
	repo := newFakeBatchRepo()
	// deliberately do NOT seed "ghost-product"

	reservations := []models.StockReservation{
		{ProductID: "ghost-product", Quantity: 1, OrderID: "order-5"},
	}

	// Act
	results, err := repo.BatchUpdateStock(context.Background(), reservations)

	// Assert — non-existent product is a soft failure (not a hard error)
	if err != nil {
		t.Fatalf("unexpected hard error for non-existent product: %v", err)
	}
	if results[0].Success {
		t.Error("expected failure for non-existent product")
	}
}

func TestBatchRelease_AfterCancel(t *testing.T) {
	// Arrange — reserve first, then release.
	repo := newFakeBatchRepo()
	repo.seed("prod-g", 10)

	reservations := []models.StockReservation{
		{ProductID: "prod-g", Quantity: 4, OrderID: "order-6"},
	}
	if _, err := repo.BatchUpdateStock(context.Background(), reservations); err != nil {
		t.Fatalf("reserve setup failed: %v", err)
	}
	// After reserve: stock=6, reserved=4

	// Act — release the reserved stock.
	if err := repo.BatchReleaseStock(context.Background(), reservations); err != nil {
		t.Fatalf("BatchReleaseStock: %v", err)
	}

	// Assert — stock restored, reserved decremented.
	if repo.products["prod-g"].stock != 10 {
		t.Errorf("expected stock=10 after release, got %d", repo.products["prod-g"].stock)
	}
	if repo.products["prod-g"].reserved != 0 {
		t.Errorf("expected reserved=0 after release, got %d", repo.products["prod-g"].reserved)
	}
}

func TestConcurrent10Reserves_1Item(t *testing.T) {
	// Arrange — only 5 units in stock; 10 goroutines each try to reserve 1.
	repo := newFakeBatchRepo()
	repo.seed("prod-h", 5)

	var (
		successes int32
		failures  int32
		wg        sync.WaitGroup
	)

	// Act
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			res, _ := repo.BatchUpdateStock(context.Background(), []models.StockReservation{
				{ProductID: "prod-h", Quantity: 1, OrderID: "order-concurrent"},
			})
			if len(res) > 0 && res[0].Success {
				atomic.AddInt32(&successes, 1)
			} else {
				atomic.AddInt32(&failures, 1)
			}
		}(i)
	}
	wg.Wait()

	// Assert — exactly 5 succeed; 5 fail due to insufficient stock.
	if successes != 5 {
		t.Errorf("expected 5 successful concurrent reserves, got %d", successes)
	}
	if failures != 5 {
		t.Errorf("expected 5 failed concurrent reserves, got %d", failures)
	}
	if repo.products["prod-h"].stock != 0 {
		t.Errorf("expected stock=0 after 5 successful reserves, got %d", repo.products["prod-h"].stock)
	}
}
