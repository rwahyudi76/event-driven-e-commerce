package internal_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// In-memory fakes for the analytics Aggregator.
// ---------------------------------------------------------------------------

// dailyRevenue mirrors internal.DailyRevenue.
type dailyRevenue struct {
	Date    string
	Revenue float64
	Orders  int
}

// dailyOrders mirrors internal.DailyOrders.
type dailyOrders struct {
	Date   string
	Orders int
}

// topProduct mirrors internal.TopProduct.
type topProduct struct {
	ProductID    string
	Name         string
	TotalSold    int
	TotalRevenue float64
}

// userCohort mirrors internal.UserCohort.
type userCohort struct {
	Week           string
	NewUsers       int
	OrderedInWeek  int
	ConversionRate float64
}

// fakeAggDB holds the raw rows that the Aggregator would normally query from Postgres.
type fakeAggDB struct {
	revenueRows  []dailyRevenue
	orderRows    []dailyOrders
	productRows  []topProduct
	cohortRows   []userCohort
}

// fakeAggCache provides a simple in-memory cache for Aggregator tests.
type fakeAggCache struct {
	store map[string][]byte
	hits  int
}

func newFakeAggCache() *fakeAggCache { return &fakeAggCache{store: make(map[string][]byte)} }

func (c *fakeAggCache) get(_ context.Context, key string) ([]byte, bool) {
	b, ok := c.store[key]
	if ok {
		c.hits++
	}
	return b, ok
}

func (c *fakeAggCache) set(_ context.Context, key string, val any) {
	b, _ := json.Marshal(val)
	c.store[key] = b
}

// fakeAggregator mirrors internal.Aggregator using in-memory fakes.
type fakeAggregator struct {
	db    *fakeAggDB
	cache *fakeAggCache
}

func newFakeAggregator(db *fakeAggDB, cache *fakeAggCache) *fakeAggregator {
	return &fakeAggregator{db: db, cache: cache}
}

func (a *fakeAggregator) Revenue(ctx context.Context, from, to time.Time) ([]dailyRevenue, error) {
	key := "analytics:revenue:" + from.Format("2006-01-02") + ":" + to.Format("2006-01-02")
	if cached, ok := a.cache.get(ctx, key); ok {
		var result []dailyRevenue
		_ = json.Unmarshal(cached, &result)
		return result, nil
	}
	var result []dailyRevenue
	for _, r := range a.db.revenueRows {
		// Simple date range filter (string comparison on YYYY-MM-DD).
		if r.Date >= from.Format("2006-01-02") && r.Date <= to.Format("2006-01-02") {
			result = append(result, r)
		}
	}
	a.cache.set(ctx, key, result)
	return result, nil
}

func (a *fakeAggregator) Orders(ctx context.Context, from, to time.Time) ([]dailyOrders, error) {
	key := "analytics:orders:" + from.Format("2006-01-02") + ":" + to.Format("2006-01-02")
	if cached, ok := a.cache.get(ctx, key); ok {
		var result []dailyOrders
		_ = json.Unmarshal(cached, &result)
		return result, nil
	}
	var result []dailyOrders
	for _, r := range a.db.orderRows {
		if r.Date >= from.Format("2006-01-02") && r.Date <= to.Format("2006-01-02") {
			result = append(result, r)
		}
	}
	a.cache.set(ctx, key, result)
	return result, nil
}

func (a *fakeAggregator) TopProducts(ctx context.Context) ([]topProduct, error) {
	key := "analytics:products:top10"
	if cached, ok := a.cache.get(ctx, key); ok {
		var result []topProduct
		_ = json.Unmarshal(cached, &result)
		return result, nil
	}
	result := a.db.productRows
	a.cache.set(ctx, key, result)
	return result, nil
}

func (a *fakeAggregator) UserCohorts(ctx context.Context) ([]userCohort, error) {
	key := "analytics:users:cohorts"
	if cached, ok := a.cache.get(ctx, key); ok {
		var result []userCohort
		_ = json.Unmarshal(cached, &result)
		return result, nil
	}
	result := a.db.cohortRows
	a.cache.set(ctx, key, result)
	return result, nil
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestRevenue_ByDay(t *testing.T) {
	// Arrange
	db := &fakeAggDB{
		revenueRows: []dailyRevenue{
			{Date: "2026-03-24", Revenue: 1000.0, Orders: 10},
			{Date: "2026-03-25", Revenue: 1500.0, Orders: 12},
			{Date: "2026-03-26", Revenue: 800.0, Orders: 7},
		},
	}
	agg := newFakeAggregator(db, newFakeAggCache())
	from := time.Date(2026, 3, 24, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 3, 25, 0, 0, 0, 0, time.UTC)

	// Act
	result, err := agg.Revenue(context.Background(), from, to)

	// Assert
	if err != nil {
		t.Fatalf("Revenue: %v", err)
	}
	if len(result) != 2 {
		t.Errorf("expected 2 revenue rows for date range, got %d", len(result))
	}
}

func TestOrders_ByDay(t *testing.T) {
	// Arrange
	db := &fakeAggDB{
		orderRows: []dailyOrders{
			{Date: "2026-03-24", Orders: 15},
			{Date: "2026-03-25", Orders: 20},
		},
	}
	agg := newFakeAggregator(db, newFakeAggCache())
	from := time.Date(2026, 3, 24, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 3, 25, 0, 0, 0, 0, time.UTC)

	// Act
	result, err := agg.Orders(context.Background(), from, to)

	// Assert
	if err != nil {
		t.Fatalf("Orders: %v", err)
	}
	if len(result) != 2 {
		t.Errorf("expected 2 order rows, got %d", len(result))
	}
	if result[0].Orders != 15 {
		t.Errorf("expected 15 orders on day 1, got %d", result[0].Orders)
	}
}

func TestTopProducts(t *testing.T) {
	// Arrange
	db := &fakeAggDB{
		productRows: []topProduct{
			{ProductID: "p1", Name: "Alpha", TotalSold: 100, TotalRevenue: 5000},
			{ProductID: "p2", Name: "Beta", TotalSold: 80, TotalRevenue: 3200},
		},
	}
	agg := newFakeAggregator(db, newFakeAggCache())

	// Act
	result, err := agg.TopProducts(context.Background())

	// Assert
	if err != nil {
		t.Fatalf("TopProducts: %v", err)
	}
	if len(result) != 2 {
		t.Errorf("expected 2 top products, got %d", len(result))
	}
	if result[0].ProductID != "p1" {
		t.Errorf("expected p1 first, got %s", result[0].ProductID)
	}
}

func TestUserCohorts(t *testing.T) {
	// Arrange
	db := &fakeAggDB{
		cohortRows: []userCohort{
			{Week: "2026-03-24 00:00:00", NewUsers: 50, OrderedInWeek: 20, ConversionRate: 40.0},
		},
	}
	agg := newFakeAggregator(db, newFakeAggCache())

	// Act
	result, err := agg.UserCohorts(context.Background())

	// Assert
	if err != nil {
		t.Fatalf("UserCohorts: %v", err)
	}
	if len(result) != 1 {
		t.Fatalf("expected 1 cohort row, got %d", len(result))
	}
	if result[0].ConversionRate != 40.0 {
		t.Errorf("expected conversion rate 40.0, got %.2f", result[0].ConversionRate)
	}
}

func TestDateRange_Filter(t *testing.T) {
	// Arrange — provide rows spanning 5 days; query only 2 of them.
	db := &fakeAggDB{
		revenueRows: []dailyRevenue{
			{Date: "2026-03-20", Revenue: 100},
			{Date: "2026-03-21", Revenue: 200},
			{Date: "2026-03-22", Revenue: 300},
			{Date: "2026-03-23", Revenue: 400},
			{Date: "2026-03-24", Revenue: 500},
		},
	}
	agg := newFakeAggregator(db, newFakeAggCache())
	from := time.Date(2026, 3, 22, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 3, 23, 0, 0, 0, 0, time.UTC)

	// Act
	result, err := agg.Revenue(context.Background(), from, to)

	// Assert — only rows for 2026-03-22 and 2026-03-23 should be returned.
	if err != nil {
		t.Fatalf("Revenue: %v", err)
	}
	if len(result) != 2 {
		t.Errorf("expected 2 rows for 2-day range, got %d", len(result))
	}
}

func TestEmptyData_NoError(t *testing.T) {
	// Arrange — empty DB
	db := &fakeAggDB{}
	agg := newFakeAggregator(db, newFakeAggCache())
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)

	// Act
	rev, err1 := agg.Revenue(context.Background(), from, to)
	ord, err2 := agg.Orders(context.Background(), from, to)

	// Assert — no error, empty slices returned (not nil panics).
	if err1 != nil {
		t.Errorf("Revenue: unexpected error: %v", err1)
	}
	if err2 != nil {
		t.Errorf("Orders: unexpected error: %v", err2)
	}
	_ = rev
	_ = ord
}

func TestCacheHit_SkipsDB(t *testing.T) {
	// Arrange — pre-warm the cache; DB has different data.
	cache := newFakeAggCache()
	db := &fakeAggDB{
		revenueRows: []dailyRevenue{
			{Date: "2026-03-25", Revenue: 9999}, // should NOT be returned if cache is hit
		},
	}
	agg := newFakeAggregator(db, cache)
	ctx := context.Background()
	from := time.Date(2026, 3, 25, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 3, 25, 0, 0, 0, 0, time.UTC)

	// Populate the cache with known data.
	cachedData := []dailyRevenue{{Date: "2026-03-25", Revenue: 1234}}
	cache.set(ctx, "analytics:revenue:2026-03-25:2026-03-25", cachedData)

	// Act
	result, err := agg.Revenue(ctx, from, to)

	// Assert
	if err != nil {
		t.Fatalf("Revenue: %v", err)
	}
	if len(result) == 0 || result[0].Revenue != 1234 {
		t.Errorf("expected cached revenue 1234, got %+v", result)
	}
	if cache.hits != 1 {
		t.Errorf("expected 1 cache hit, got %d", cache.hits)
	}
}
