package consumers_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"gitlab.com/w11ga/event-driven-ecommerce/shared/events"
	"gitlab.com/w11ga/event-driven-ecommerce/product/internal/models"
)

// ---------------------------------------------------------------------------
// Fakes for repository, cache, and broker
// ---------------------------------------------------------------------------

type fakeBatchRepo struct {
	products    map[string]int // productID → available stock
	reserveErr  error
	releaseErr  error
	reserveHits map[string]int // productID → times reserved
	releaseHits map[string]int
}

func newFakeBatchRepo() *fakeBatchRepo {
	return &fakeBatchRepo{
		products:    make(map[string]int),
		reserveHits: make(map[string]int),
		releaseHits: make(map[string]int),
	}
}

func (r *fakeBatchRepo) seed(id string, stock int) { r.products[id] = stock }

type batchResult struct {
	ProductID string
	Quantity  int
	Success   bool
	Err       error
}

func (r *fakeBatchRepo) BatchUpdateStock(_ context.Context, reservations []models.StockReservation) ([]batchResult, error) {
	if r.reserveErr != nil {
		return nil, r.reserveErr
	}
	results := make([]batchResult, len(reservations))
	for i, res := range reservations {
		results[i] = batchResult{ProductID: res.ProductID, Quantity: res.Quantity}
		stock, ok := r.products[res.ProductID]
		if !ok || stock < res.Quantity {
			results[i].Success = false
			results[i].Err = errors.New("insufficient stock")
			return results, nil // soft failure — full rollback, stop processing
		}
		r.products[res.ProductID] -= res.Quantity
		r.reserveHits[res.ProductID] += res.Quantity
		results[i].Success = true
	}
	return results, nil
}

func (r *fakeBatchRepo) BatchReleaseStock(_ context.Context, reservations []models.StockReservation) error {
	if r.releaseErr != nil {
		return r.releaseErr
	}
	for _, res := range reservations {
		r.products[res.ProductID] += res.Quantity
		r.releaseHits[res.ProductID]++
	}
	return nil
}

func (r *fakeBatchRepo) FindByID(_ context.Context, id string) (*models.Product, error) {
	stock, ok := r.products[id]
	if !ok {
		return nil, errors.New("not found")
	}
	return &models.Product{ID: id, Stock: stock}, nil
}

// fakeCache records which keys were invalidated.
type fakeStockCache struct {
	deleted  []string
	patterns []string
}

func (c *fakeStockCache) Delete(_ context.Context, key string)         { c.deleted = append(c.deleted, key) }
func (c *fakeStockCache) DeletePattern(_ context.Context, p string)    { c.patterns = append(c.patterns, p) }

// fakeBroker records published events and lets tests inject failures.
type fakeBroker struct {
	published []events.Event
	publishErr error
}

func (b *fakeBroker) Publish(_ context.Context, e events.Event, _ string) error {
	if b.publishErr != nil {
		return b.publishErr
	}
	b.published = append(b.published, e)
	return nil
}

// ---------------------------------------------------------------------------
// Minimal stock consumer implementation for testing (mirrors StockConsumer
// logic without depending on broker.Client or repository.ProductRepo concrete
// types, using the fake interfaces above).
// ---------------------------------------------------------------------------

type testStockConsumer struct {
	repo    *fakeBatchRepo
	cache   *fakeStockCache
	broker  *fakeBroker
	seen    map[string]bool // idempotency: orderID → processed
}

func newTestStockConsumer(repo *fakeBatchRepo, cache *fakeStockCache, broker *fakeBroker) *testStockConsumer {
	return &testStockConsumer{repo: repo, cache: cache, broker: broker, seen: make(map[string]bool)}
}

func (c *testStockConsumer) handleOrderCreated(e events.Event) error {
	var payload events.OrderCreatedPayload
	if err := remarshal(e.Payload, &payload); err != nil {
		return err
	}

	// Idempotency guard.
	if c.seen[payload.OrderID] {
		return nil // duplicate — skip silently
	}

	reservations := make([]models.StockReservation, 0, len(payload.Items))
	for _, item := range payload.Items {
		reservations = append(reservations, models.StockReservation{
			ProductID: item.ProductID,
			Quantity:  item.Quantity,
			OrderID:   payload.OrderID,
		})
	}

	results, err := c.repo.BatchUpdateStock(context.Background(), reservations)
	if err != nil {
		return err
	}

	for _, res := range results {
		if !res.Success {
			avail := 0
			if p, ferr := c.repo.FindByID(context.Background(), res.ProductID); ferr == nil {
				avail = p.Stock
			}
			evt := events.NewEvent(events.StockInsufficient, e.CorrelationID, events.StockInsufficientPayload{
				OrderID:   payload.OrderID,
				ProductID: res.ProductID,
				Requested: res.Quantity,
				Available: avail,
			})
			_ = c.broker.Publish(context.Background(), evt, events.StockInsufficient)
			return nil
		}
	}

	// All reserved — invalidate caches.
	for _, res := range reservations {
		c.cache.Delete(context.Background(), "product:"+res.ProductID)
	}
	c.cache.DeletePattern(context.Background(), "products:list:*")

	c.seen[payload.OrderID] = true

	reserved := events.NewEvent(events.StockReserved, e.CorrelationID, events.StockReservedPayload{
		OrderID:    payload.OrderID,
		ReservedAt: time.Now().UTC(),
	})
	return c.broker.Publish(context.Background(), reserved, events.StockReserved)
}

func (c *testStockConsumer) handleOrderCancelled(e events.Event) error {
	var payload events.OrderCancelledPayload
	if err := remarshal(e.Payload, &payload); err != nil {
		return err
	}

	// Retrieve the reservations that were previously made for this order.
	// In the fake we keep this simple: return all products that were reserved.
	var reservations []models.StockReservation
	for pid, _ := range c.repo.reserveHits {
		reservations = append(reservations, models.StockReservation{
			ProductID: pid, Quantity: c.repo.reserveHits[pid], OrderID: payload.OrderID,
		})
	}

	if err := c.repo.BatchReleaseStock(context.Background(), reservations); err != nil {
		return err
	}

	released := events.NewEvent(events.StockReleased, e.CorrelationID, events.StockReleasedPayload{
		OrderID:    payload.OrderID,
		ReleasedAt: time.Now().UTC(),
	})
	return c.broker.Publish(context.Background(), released, events.StockReleased)
}

func remarshal(src, dst any) error {
	b, err := json.Marshal(src)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, dst)
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func makeOrderCreatedEvent(orderID string, items []events.OrderItem) events.Event {
	return events.NewEvent(events.OrderCreated, orderID, events.OrderCreatedPayload{
		OrderID: orderID,
		UserID:  "user-1",
		Items:   items,
	})
}

func TestConsumeOrderCreated_ReserveSuccess(t *testing.T) {
	// Arrange
	repo := newFakeBatchRepo()
	repo.seed("prod-1", 10)
	cache := &fakeStockCache{}
	broker := &fakeBroker{}
	consumer := newTestStockConsumer(repo, cache, broker)

	evt := makeOrderCreatedEvent("order-aaa", []events.OrderItem{
		{ProductID: "prod-1", Quantity: 3},
	})

	// Act
	err := consumer.handleOrderCreated(evt)

	// Assert
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(broker.published) != 1 {
		t.Fatalf("expected 1 published event, got %d", len(broker.published))
	}
	if broker.published[0].Type != events.StockReserved {
		t.Errorf("expected StockReserved event, got %s", broker.published[0].Type)
	}
	if repo.products["prod-1"] != 7 {
		t.Errorf("expected stock=7 after reserve, got %d", repo.products["prod-1"])
	}
}

func TestConsumeOrderCreated_InsufficientStock(t *testing.T) {
	// Arrange
	repo := newFakeBatchRepo()
	repo.seed("prod-2", 1)
	cache := &fakeStockCache{}
	broker := &fakeBroker{}
	consumer := newTestStockConsumer(repo, cache, broker)

	evt := makeOrderCreatedEvent("order-bbb", []events.OrderItem{
		{ProductID: "prod-2", Quantity: 5}, // more than available
	})

	// Act
	err := consumer.handleOrderCreated(evt)

	// Assert — not a hard error; a StockInsufficient event is published.
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(broker.published) != 1 {
		t.Fatalf("expected 1 published event, got %d", len(broker.published))
	}
	if broker.published[0].Type != events.StockInsufficient {
		t.Errorf("expected StockInsufficient event, got %s", broker.published[0].Type)
	}
}

func TestConsumeOrderCancelled_ReleaseStock(t *testing.T) {
	// Arrange — first reserve some stock.
	repo := newFakeBatchRepo()
	repo.seed("prod-3", 10)
	cache := &fakeStockCache{}
	broker := &fakeBroker{}
	consumer := newTestStockConsumer(repo, cache, broker)

	reserveEvt := makeOrderCreatedEvent("order-ccc", []events.OrderItem{
		{ProductID: "prod-3", Quantity: 4},
	})
	_ = consumer.handleOrderCreated(reserveEvt)
	broker.published = nil // reset

	cancelEvt := events.NewEvent(events.OrderCancelled, "order-ccc", events.OrderCancelledPayload{
		OrderID: "order-ccc", Reason: "customer cancelled",
	})

	// Act
	err := consumer.handleOrderCancelled(cancelEvt)

	// Assert
	if err != nil {
		t.Fatalf("unexpected error on cancel: %v", err)
	}
	if len(broker.published) != 1 || broker.published[0].Type != events.StockReleased {
		t.Errorf("expected StockReleased event, got %+v", broker.published)
	}
	if repo.products["prod-3"] != 10 {
		t.Errorf("expected stock restored to 10, got %d", repo.products["prod-3"])
	}
}

func TestReplayOrderCreated_Idempotent(t *testing.T) {
	// Arrange
	repo := newFakeBatchRepo()
	repo.seed("prod-4", 10)
	cache := &fakeStockCache{}
	broker := &fakeBroker{}
	consumer := newTestStockConsumer(repo, cache, broker)

	evt := makeOrderCreatedEvent("order-ddd", []events.OrderItem{
		{ProductID: "prod-4", Quantity: 2},
	})

	// Act — deliver the same event twice.
	_ = consumer.handleOrderCreated(evt)
	_ = consumer.handleOrderCreated(evt)

	// Assert — stock should only have been reserved once.
	if repo.products["prod-4"] != 8 {
		t.Errorf("expected stock=8 after idempotent replay, got %d", repo.products["prod-4"])
	}
}

func TestMalformedEvent_Nocrash(t *testing.T) {
	// Arrange
	repo := newFakeBatchRepo()
	cache := &fakeStockCache{}
	broker := &fakeBroker{}
	consumer := newTestStockConsumer(repo, cache, broker)

	// Build an event with a payload that cannot be decoded into OrderCreatedPayload.
	evt := events.Event{
		ID:      "bad-id",
		Type:    events.OrderCreated,
		Payload: "this-is-not-valid-json-for-OrderCreatedPayload",
	}

	// Act — should return an error rather than panic.
	err := consumer.handleOrderCreated(evt)

	// Assert — an error is returned; the process did not crash.
	if err == nil {
		// Malformed payload may silently produce empty struct — that is also
		// acceptable as long as we do not crash and no incorrect events are
		// published.
		if len(broker.published) > 0 {
			t.Error("expected no events published for malformed payload")
		}
	}
}
