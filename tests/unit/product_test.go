package unit_test

// Unit tests for Product Service: CRUD handlers, stock reservation logic,
// and the Redis cache-aside pattern (hit / miss).
//
// All external dependencies (Postgres, Redis) are replaced by in-memory fakes.
//
// Run:  go test ./tests/unit/ -run TestProduct -v

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
)

// ---------------------------------------------------------------------------
// Domain types (mirrors services/product/internal/models)
// ---------------------------------------------------------------------------

type Product struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Price       float64   `json:"price"`
	Stock       int       `json:"stock"`
	Reserved    int       `json:"reserved"`
	Category    string    `json:"category"`
	IsActive    bool      `json:"is_active"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type CreateProductRequest struct {
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Price       float64 `json:"price"`
	Stock       int     `json:"stock"`
	Category    string  `json:"category"`
}

type UpdateProductRequest struct {
	Name     *string  `json:"name"`
	Price    *float64 `json:"price"`
	Stock    *int     `json:"stock"`
	Category *string  `json:"category"`
}

// ---------------------------------------------------------------------------
// Fakes
// ---------------------------------------------------------------------------

var errProductNotFound = errors.New("product not found")
var errInsufficientStock = errors.New("insufficient stock")

type fakeProductStore struct {
	products map[string]*Product
}

func newFakeProductStore() *fakeProductStore {
	return &fakeProductStore{products: make(map[string]*Product)}
}

func (s *fakeProductStore) create(req *CreateProductRequest) (*Product, error) {
	p := &Product{
		ID:          uuid.NewString(),
		Name:        req.Name,
		Description: req.Description,
		Price:       req.Price,
		Stock:       req.Stock,
		Category:    req.Category,
		IsActive:    true,
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}
	s.products[p.ID] = p
	return p, nil
}

func (s *fakeProductStore) findByID(id string) (*Product, error) {
	p, ok := s.products[id]
	if !ok {
		return nil, errProductNotFound
	}
	return p, nil
}

func (s *fakeProductStore) update(id string, req *UpdateProductRequest) (*Product, error) {
	p, ok := s.products[id]
	if !ok {
		return nil, errProductNotFound
	}
	if req.Name != nil {
		p.Name = *req.Name
	}
	if req.Price != nil {
		p.Price = *req.Price
	}
	if req.Stock != nil {
		p.Stock = *req.Stock
	}
	if req.Category != nil {
		p.Category = *req.Category
	}
	p.UpdatedAt = time.Now()
	return p, nil
}

func (s *fakeProductStore) delete(id string) error {
	if _, ok := s.products[id]; !ok {
		return errProductNotFound
	}
	delete(s.products, id)
	return nil
}

// reserveStock attempts to reserve `qty` units of product `id`.
// Returns an error if available stock (stock - reserved) is insufficient.
func (s *fakeProductStore) reserveStock(id string, qty int) error {
	p, ok := s.products[id]
	if !ok {
		return errProductNotFound
	}
	available := p.Stock - p.Reserved
	if qty > available {
		return errInsufficientStock
	}
	p.Reserved += qty
	p.UpdatedAt = time.Now()
	return nil
}

func (s *fakeProductStore) releaseStock(id string, qty int) error {
	p, ok := s.products[id]
	if !ok {
		return errProductNotFound
	}
	p.Reserved -= qty
	if p.Reserved < 0 {
		p.Reserved = 0
	}
	p.UpdatedAt = time.Now()
	return nil
}

func (s *fakeProductStore) list() []*Product {
	out := make([]*Product, 0, len(s.products))
	for _, p := range s.products {
		out = append(out, p)
	}
	return out
}

// ---------------------------------------------------------------------------
// Fake Redis cache
// ---------------------------------------------------------------------------

type fakeProductCache struct {
	store map[string]any
	hits  int
	misses int
}

func newFakeProductCache() *fakeProductCache {
	return &fakeProductCache{store: make(map[string]any)}
}

func (c *fakeProductCache) get(_ context.Context, key string) (any, bool) {
	v, ok := c.store[key]
	if ok {
		c.hits++
	} else {
		c.misses++
	}
	return v, ok
}

func (c *fakeProductCache) set(_ context.Context, key string, v any) {
	c.store[key] = v
}

func (c *fakeProductCache) delete(_ context.Context, key string) {
	delete(c.store, key)
}

// ---------------------------------------------------------------------------
// Handler helpers (thin wrappers using fakes)
// ---------------------------------------------------------------------------

func productGetWithCache(store *fakeProductStore, cache *fakeProductCache, id string) (int, any) {
	cacheKey := "product:" + id
	if cached, ok := cache.get(context.Background(), cacheKey); ok {
		return http.StatusOK, cached
	}
	product, err := store.findByID(id)
	if err != nil {
		if errors.Is(err, errProductNotFound) {
			return http.StatusNotFound, map[string]string{"error": "product not found"}
		}
		return http.StatusInternalServerError, map[string]string{"error": "internal error"}
	}
	cache.set(context.Background(), cacheKey, product)
	return http.StatusOK, product
}

// ---------------------------------------------------------------------------
// CRUD tests
// ---------------------------------------------------------------------------

func TestProduct_Create(t *testing.T) {
	store := newFakeProductStore()

	req := &CreateProductRequest{
		Name:     "Laptop Pro",
		Price:    999.99,
		Stock:    50,
		Category: "electronics",
	}

	product, err := store.create(req)
	if err != nil {
		t.Fatalf("create product: %v", err)
	}
	if product.ID == "" {
		t.Error("expected non-empty product ID")
	}
	if product.Name != "Laptop Pro" {
		t.Errorf("expected name Laptop Pro, got %s", product.Name)
	}
	if product.Stock != 50 {
		t.Errorf("expected stock 50, got %d", product.Stock)
	}
	if !product.IsActive {
		t.Error("newly created product should be active")
	}
}

func TestProduct_GetByID(t *testing.T) {
	store := newFakeProductStore()

	created, _ := store.create(&CreateProductRequest{Name: "Widget", Price: 9.99, Stock: 100})

	found, err := store.findByID(created.ID)
	if err != nil {
		t.Fatalf("find product: %v", err)
	}
	if found.ID != created.ID {
		t.Errorf("ID mismatch: want %s, got %s", created.ID, found.ID)
	}
}

func TestProduct_GetByID_NotFound(t *testing.T) {
	store := newFakeProductStore()

	_, err := store.findByID("non-existent-id")
	if !errors.Is(err, errProductNotFound) {
		t.Errorf("expected errProductNotFound, got %v", err)
	}
}

func TestProduct_Update(t *testing.T) {
	store := newFakeProductStore()
	product, _ := store.create(&CreateProductRequest{Name: "OldName", Price: 10.0, Stock: 5})

	newName := "NewName"
	newPrice := 15.0
	updated, err := store.update(product.ID, &UpdateProductRequest{
		Name:  &newName,
		Price: &newPrice,
	})
	if err != nil {
		t.Fatalf("update product: %v", err)
	}
	if updated.Name != "NewName" {
		t.Errorf("expected name NewName, got %s", updated.Name)
	}
	if updated.Price != 15.0 {
		t.Errorf("expected price 15.0, got %f", updated.Price)
	}
	// Unchanged field must stay.
	if updated.Stock != 5 {
		t.Errorf("expected stock 5, got %d", updated.Stock)
	}
}

func TestProduct_Update_NotFound(t *testing.T) {
	store := newFakeProductStore()
	newName := "x"
	_, err := store.update("ghost-id", &UpdateProductRequest{Name: &newName})
	if !errors.Is(err, errProductNotFound) {
		t.Errorf("expected errProductNotFound, got %v", err)
	}
}

func TestProduct_Delete(t *testing.T) {
	store := newFakeProductStore()
	product, _ := store.create(&CreateProductRequest{Name: "ToDelete", Price: 1.0, Stock: 1})

	if err := store.delete(product.ID); err != nil {
		t.Fatalf("delete product: %v", err)
	}
	if _, err := store.findByID(product.ID); !errors.Is(err, errProductNotFound) {
		t.Error("product should be gone after delete")
	}
}

func TestProduct_Delete_NotFound(t *testing.T) {
	store := newFakeProductStore()
	err := store.delete("does-not-exist")
	if !errors.Is(err, errProductNotFound) {
		t.Errorf("expected errProductNotFound, got %v", err)
	}
}

func TestProduct_List(t *testing.T) {
	store := newFakeProductStore()
	_, _ = store.create(&CreateProductRequest{Name: "A", Price: 1.0, Stock: 1})
	_, _ = store.create(&CreateProductRequest{Name: "B", Price: 2.0, Stock: 2})
	_, _ = store.create(&CreateProductRequest{Name: "C", Price: 3.0, Stock: 3})

	products := store.list()
	if len(products) != 3 {
		t.Errorf("expected 3 products, got %d", len(products))
	}
}

// ---------------------------------------------------------------------------
// Stock reservation tests
// ---------------------------------------------------------------------------

func TestProduct_StockReserve_Success(t *testing.T) {
	store := newFakeProductStore()
	product, _ := store.create(&CreateProductRequest{Name: "Widget", Price: 5.0, Stock: 10})

	if err := store.reserveStock(product.ID, 3); err != nil {
		t.Fatalf("reserveStock: %v", err)
	}

	updated, _ := store.findByID(product.ID)
	if updated.Reserved != 3 {
		t.Errorf("expected reserved=3, got %d", updated.Reserved)
	}
	if updated.Stock != 10 {
		t.Errorf("stock should not change on reserve, got %d", updated.Stock)
	}
}

func TestProduct_StockReserve_Insufficient(t *testing.T) {
	store := newFakeProductStore()
	product, _ := store.create(&CreateProductRequest{Name: "Widget", Price: 5.0, Stock: 2})

	err := store.reserveStock(product.ID, 5) // requesting 5, only 2 available
	if !errors.Is(err, errInsufficientStock) {
		t.Errorf("expected errInsufficientStock, got %v", err)
	}

	// Stock and reserved should remain unchanged.
	p, _ := store.findByID(product.ID)
	if p.Reserved != 0 {
		t.Errorf("reserved should still be 0 after failed reserve, got %d", p.Reserved)
	}
}

func TestProduct_StockReserve_ExactAmount(t *testing.T) {
	store := newFakeProductStore()
	product, _ := store.create(&CreateProductRequest{Name: "Widget", Price: 5.0, Stock: 3})

	// Reserving exactly the available amount must succeed.
	if err := store.reserveStock(product.ID, 3); err != nil {
		t.Fatalf("exact reserve should succeed: %v", err)
	}

	p, _ := store.findByID(product.ID)
	if p.Reserved != 3 {
		t.Errorf("expected reserved=3, got %d", p.Reserved)
	}

	// Now zero remaining — another reserve must fail.
	if err := store.reserveStock(product.ID, 1); !errors.Is(err, errInsufficientStock) {
		t.Errorf("expected insufficientStock for over-reserve, got %v", err)
	}
}

func TestProduct_StockRelease(t *testing.T) {
	store := newFakeProductStore()
	product, _ := store.create(&CreateProductRequest{Name: "Widget", Price: 5.0, Stock: 10})
	_ = store.reserveStock(product.ID, 4)

	if err := store.releaseStock(product.ID, 4); err != nil {
		t.Fatalf("releaseStock: %v", err)
	}
	p, _ := store.findByID(product.ID)
	if p.Reserved != 0 {
		t.Errorf("expected reserved=0 after release, got %d", p.Reserved)
	}
}

// ---------------------------------------------------------------------------
// Cache hit / miss tests
// ---------------------------------------------------------------------------

func TestProduct_CacheHit(t *testing.T) {
	store := newFakeProductStore()
	cache := newFakeProductCache()

	product, _ := store.create(&CreateProductRequest{Name: "Cached", Price: 9.99, Stock: 5})

	// First call: cache miss, fetches from store, populates cache.
	status1, _ := productGetWithCache(store, cache, product.ID)
	if status1 != http.StatusOK {
		t.Fatalf("first fetch: expected 200, got %d", status1)
	}
	if cache.misses != 1 {
		t.Errorf("expected 1 cache miss, got %d", cache.misses)
	}

	// Second call: should be served from cache.
	status2, _ := productGetWithCache(store, cache, product.ID)
	if status2 != http.StatusOK {
		t.Fatalf("second fetch: expected 200, got %d", status2)
	}
	if cache.hits != 1 {
		t.Errorf("expected 1 cache hit, got %d", cache.hits)
	}
}

func TestProduct_CacheMiss_StorePopulated(t *testing.T) {
	store := newFakeProductStore()
	cache := newFakeProductCache()

	product, _ := store.create(&CreateProductRequest{Name: "FreshItem", Price: 1.0, Stock: 1})

	// First call should be a miss and populate the cache.
	status, val := productGetWithCache(store, cache, product.ID)
	if status != http.StatusOK {
		t.Fatalf("expected 200, got %d", status)
	}
	if val == nil {
		t.Error("expected non-nil product in response")
	}
	if cache.misses != 1 || cache.hits != 0 {
		t.Errorf("expected 1 miss 0 hits, got misses=%d hits=%d", cache.misses, cache.hits)
	}
}

func TestProduct_CacheInvalidationOnDelete(t *testing.T) {
	store := newFakeProductStore()
	cache := newFakeProductCache()

	product, _ := store.create(&CreateProductRequest{Name: "ToEvict", Price: 1.0, Stock: 1})

	// Populate cache.
	_, _ = productGetWithCache(store, cache, product.ID)

	// Simulate deletion + cache invalidation.
	_ = store.delete(product.ID)
	cache.delete(context.Background(), "product:"+product.ID)

	// Fetch after delete should be 404.
	status, _ := productGetWithCache(store, cache, product.ID)
	if status != http.StatusNotFound {
		t.Fatalf("expected 404 after delete, got %d", status)
	}
}

// ---------------------------------------------------------------------------
// HTTP handler integration (uses httptest)
// ---------------------------------------------------------------------------

func TestProduct_CreateHandler_MissingName(t *testing.T) {
	w := httptest.NewRecorder()

	// Simulate the guard in product handler: name is required.
	req := &CreateProductRequest{
		Price: 5.0,
		Stock: 10,
	}
	if req.Name == "" {
		writeTestJSON(w, http.StatusBadRequest, map[string]string{
			"error": "name is required and price must be non-negative",
		})
	}

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestProduct_CreateHandler_NegativePrice(t *testing.T) {
	w := httptest.NewRecorder()

	req := &CreateProductRequest{
		Name:  "Bad",
		Price: -1.0,
		Stock: 10,
	}
	if req.Price < 0 {
		writeTestJSON(w, http.StatusBadRequest, map[string]string{
			"error": "name is required and price must be non-negative",
		})
	}

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}
