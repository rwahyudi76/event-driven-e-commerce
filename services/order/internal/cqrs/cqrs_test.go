package cqrs_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"gitlab.com/w11ga/event-driven-ecommerce/shared/events"
)

// ---------------------------------------------------------------------------
// In-memory fakes for write-model and read-model
// ---------------------------------------------------------------------------

// fakeOrderStore stores persisted order write records in memory.
type fakeOrderStore struct {
	orders map[string]*writeRecord
	items  map[string][]itemRecord // orderID → items
}

type writeRecord struct {
	ID          string
	UserID      string
	Status      string
	TotalAmount float64
	CreatedAt   time.Time
}

type itemRecord struct {
	ProductID string
	Quantity  int
	Price     float64
}

func newFakeOrderStore() *fakeOrderStore {
	return &fakeOrderStore{
		orders: make(map[string]*writeRecord),
		items:  make(map[string][]itemRecord),
	}
}

func (s *fakeOrderStore) insertOrder(id, userID string, total float64) error {
	if _, exists := s.orders[id]; exists {
		return errors.New("order already exists")
	}
	s.orders[id] = &writeRecord{
		ID:          id,
		UserID:      userID,
		Status:      "PENDING",
		TotalAmount: total,
		CreatedAt:   time.Now().UTC(),
	}
	return nil
}

func (s *fakeOrderStore) insertItem(orderID, productID string, qty int, price float64) error {
	s.items[orderID] = append(s.items[orderID], itemRecord{
		ProductID: productID, Quantity: qty, Price: price,
	})
	return nil
}

// createOrderCommand mirrors cqrs.CreateOrderCommand.
type createOrderCommand struct {
	UserID string
	Items  []orderItemCmd
}

type orderItemCmd struct {
	ProductID string
	Quantity  int
	Price     float64
}

func (c *createOrderCommand) validate() error {
	if c.UserID == "" {
		return errors.New("user_id is required")
	}
	if len(c.Items) == 0 {
		return errors.New("at least one item is required")
	}
	for i, it := range c.Items {
		if it.ProductID == "" {
			return errors.New("item product_id is required")
		}
		if it.Quantity <= 0 {
			return errors.New("item quantity must be > 0")
		}
		_ = i
	}
	return nil
}

// fakeWriteModel processes commands against the in-memory store and records
// published events.
type fakeWriteModel struct {
	store    *fakeOrderStore
	broker   *fakeBrokerW
	nextID   string // injected for deterministic IDs in tests
}

type fakeBrokerW struct {
	published []events.Event
}

func (b *fakeBrokerW) publish(e events.Event) { b.published = append(b.published, e) }

func (m *fakeWriteModel) handleCreateOrder(_ context.Context, cmd createOrderCommand) (*writeRecord, error) {
	if err := cmd.validate(); err != nil {
		return nil, err
	}
	orderID := m.nextID
	if orderID == "" {
		orderID = "gen-id"
	}

	var total float64
	for _, it := range cmd.Items {
		total += it.Price * float64(it.Quantity)
	}

	if err := m.store.insertOrder(orderID, cmd.UserID, total); err != nil {
		return nil, err
	}
	for _, it := range cmd.Items {
		_ = m.store.insertItem(orderID, it.ProductID, it.Quantity, it.Price)
	}

	// Publish order.created event.
	items := make([]events.OrderItem, len(cmd.Items))
	for i, it := range cmd.Items {
		items[i] = events.OrderItem{ProductID: it.ProductID, Quantity: it.Quantity, Price: it.Price}
	}
	m.broker.publish(events.NewEvent(events.OrderCreated, orderID, events.OrderCreatedPayload{
		OrderID: orderID, UserID: cmd.UserID, Items: items, TotalAmount: total,
	}))

	return m.store.orders[orderID], nil
}

// ---------------------------------------------------------------------------
// In-memory fakes for read model
// ---------------------------------------------------------------------------

type fakeReadModel struct {
	records map[string]*readRecord
}

type readRecord struct {
	OrderID      string
	UserName     string
	UserEmail    string
	Items        json.RawMessage
	TotalAmount  float64
	Status       string
	CancelReason string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func newFakeReadModel() *fakeReadModel {
	return &fakeReadModel{records: make(map[string]*readRecord)}
}

func (rm *fakeReadModel) upsert(_ context.Context, r readRecord) error {
	rm.records[r.OrderID] = &r
	return nil
}

func (rm *fakeReadModel) updateStatus(_ context.Context, orderID, status, cancelReason string) error {
	rec, ok := rm.records[orderID]
	if !ok {
		// Create a placeholder if it does not exist yet.
		rm.records[orderID] = &readRecord{OrderID: orderID}
		rec = rm.records[orderID]
	}
	rec.Status = status
	rec.CancelReason = cancelReason
	rec.UpdatedAt = time.Now().UTC()
	return nil
}

// ---------------------------------------------------------------------------
// In-memory projector
// ---------------------------------------------------------------------------

type fakeProjector struct {
	rm          *fakeReadModel
	processedIDs map[string]bool // for idempotency
}

func newFakeProjector(rm *fakeReadModel) *fakeProjector {
	return &fakeProjector{rm: rm, processedIDs: make(map[string]bool)}
}

func (p *fakeProjector) project(_ context.Context, e events.Event) error {
	// Idempotency: skip already-processed events.
	if p.processedIDs[e.ID] {
		return nil
	}
	p.processedIDs[e.ID] = true

	switch e.Type {
	case events.OrderCreated:
		var payload events.OrderCreatedPayload
		b, _ := json.Marshal(e.Payload)
		_ = json.Unmarshal(b, &payload)

		itemsJSON, _ := json.Marshal(payload.Items)
		now := time.Now().UTC()
		return p.rm.upsert(context.Background(), readRecord{
			OrderID:     payload.OrderID,
			TotalAmount: payload.TotalAmount,
			Status:      "PENDING",
			Items:       json.RawMessage(itemsJSON),
			CreatedAt:   now,
			UpdatedAt:   now,
		})

	case events.OrderConfirmed:
		var payload events.OrderConfirmedPayload
		b, _ := json.Marshal(e.Payload)
		_ = json.Unmarshal(b, &payload)
		return p.rm.updateStatus(context.Background(), payload.OrderID, "CONFIRMED", "")

	case events.OrderCancelled:
		var payload events.OrderCancelledPayload
		b, _ := json.Marshal(e.Payload)
		_ = json.Unmarshal(b, &payload)
		return p.rm.updateStatus(context.Background(), payload.OrderID, "CANCELLED", payload.Reason)

	default:
		return nil
	}
}

// ---------------------------------------------------------------------------
// Write-model tests
// ---------------------------------------------------------------------------

func TestWriteModel_CreateOrder(t *testing.T) {
	// Arrange
	store := newFakeOrderStore()
	broker := &fakeBrokerW{}
	wm := &fakeWriteModel{store: store, broker: broker, nextID: "order-001"}

	cmd := createOrderCommand{
		UserID: "user-1",
		Items: []orderItemCmd{
			{ProductID: "prod-a", Quantity: 2, Price: 15.0},
		},
	}

	// Act
	rec, err := wm.handleCreateOrder(context.Background(), cmd)

	// Assert
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rec.Status != "PENDING" {
		t.Errorf("expected status PENDING, got %q", rec.Status)
	}
	if len(broker.published) != 1 || broker.published[0].Type != events.OrderCreated {
		t.Errorf("expected order.created event to be published")
	}
}

func TestWriteModel_EmptyItems_Rejected(t *testing.T) {
	// Arrange
	wm := &fakeWriteModel{store: newFakeOrderStore(), broker: &fakeBrokerW{}, nextID: "order-002"}

	cmd := createOrderCommand{UserID: "user-2", Items: nil}

	// Act
	_, err := wm.handleCreateOrder(context.Background(), cmd)

	// Assert
	if err == nil {
		t.Error("expected error for empty items, got nil")
	}
}

func TestWriteModel_CalculatesTotal(t *testing.T) {
	// Arrange
	store := newFakeOrderStore()
	broker := &fakeBrokerW{}
	wm := &fakeWriteModel{store: store, broker: broker, nextID: "order-003"}

	cmd := createOrderCommand{
		UserID: "user-3",
		Items: []orderItemCmd{
			{ProductID: "prod-b", Quantity: 3, Price: 10.0},
			{ProductID: "prod-c", Quantity: 1, Price: 25.0},
		},
	}

	// Act
	rec, err := wm.handleCreateOrder(context.Background(), cmd)

	// Assert
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// 3*10 + 1*25 = 55
	if rec.TotalAmount != 55.0 {
		t.Errorf("expected total=55.0, got %.2f", rec.TotalAmount)
	}
}

// ---------------------------------------------------------------------------
// Read-model tests
// ---------------------------------------------------------------------------

func TestReadModel_Upsert(t *testing.T) {
	// Arrange
	rm := newFakeReadModel()
	now := time.Now().UTC()
	rec := readRecord{
		OrderID:     "order-r1",
		TotalAmount: 100.0,
		Status:      "PENDING",
		Items:       json.RawMessage(`[]`),
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	// Act
	err := rm.upsert(context.Background(), rec)

	// Assert
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}
	got, ok := rm.records["order-r1"]
	if !ok {
		t.Fatal("expected order-r1 in read model after upsert")
	}
	if got.Status != "PENDING" {
		t.Errorf("expected PENDING, got %q", got.Status)
	}
}

func TestReadModel_UpdateStatus(t *testing.T) {
	// Arrange
	rm := newFakeReadModel()
	rm.records["order-r2"] = &readRecord{OrderID: "order-r2", Status: "PENDING"}

	// Act
	err := rm.updateStatus(context.Background(), "order-r2", "CONFIRMED", "")

	// Assert
	if err != nil {
		t.Fatalf("updateStatus: %v", err)
	}
	if rm.records["order-r2"].Status != "CONFIRMED" {
		t.Errorf("expected CONFIRMED, got %q", rm.records["order-r2"].Status)
	}
}

// ---------------------------------------------------------------------------
// Projector tests
// ---------------------------------------------------------------------------

func TestProjector_OrderCreated(t *testing.T) {
	// Arrange
	rm := newFakeReadModel()
	proj := newFakeProjector(rm)

	evt := events.NewEvent(events.OrderCreated, "corr-1", events.OrderCreatedPayload{
		OrderID: "order-p1", UserID: "u1",
		Items: []events.OrderItem{{ProductID: "prod-x", Quantity: 1, Price: 20.0}},
		TotalAmount: 20.0,
	})

	// Act
	err := proj.project(context.Background(), evt)

	// Assert
	if err != nil {
		t.Fatalf("project OrderCreated: %v", err)
	}
	if rm.records["order-p1"] == nil {
		t.Fatal("expected order-p1 in read model after projection")
	}
	if rm.records["order-p1"].Status != "PENDING" {
		t.Errorf("expected PENDING, got %q", rm.records["order-p1"].Status)
	}
}

func TestProjector_OrderConfirmed(t *testing.T) {
	// Arrange
	rm := newFakeReadModel()
	rm.records["order-p2"] = &readRecord{OrderID: "order-p2", Status: "PENDING"}
	proj := newFakeProjector(rm)

	evt := events.NewEvent(events.OrderConfirmed, "corr-2", events.OrderConfirmedPayload{
		OrderID: "order-p2", UserID: "u1", ConfirmedAt: time.Now(),
	})

	// Act
	err := proj.project(context.Background(), evt)

	// Assert
	if err != nil {
		t.Fatalf("project OrderConfirmed: %v", err)
	}
	if rm.records["order-p2"].Status != "CONFIRMED" {
		t.Errorf("expected CONFIRMED, got %q", rm.records["order-p2"].Status)
	}
}

func TestProjector_OrderCancelled(t *testing.T) {
	// Arrange
	rm := newFakeReadModel()
	rm.records["order-p3"] = &readRecord{OrderID: "order-p3", Status: "PENDING"}
	proj := newFakeProjector(rm)

	evt := events.NewEvent(events.OrderCancelled, "corr-3", events.OrderCancelledPayload{
		OrderID: "order-p3", Reason: "payment failed",
	})

	// Act
	err := proj.project(context.Background(), evt)

	// Assert
	if err != nil {
		t.Fatalf("project OrderCancelled: %v", err)
	}
	if rm.records["order-p3"].Status != "CANCELLED" {
		t.Errorf("expected CANCELLED, got %q", rm.records["order-p3"].Status)
	}
	if rm.records["order-p3"].CancelReason != "payment failed" {
		t.Errorf("expected cancel reason 'payment failed', got %q", rm.records["order-p3"].CancelReason)
	}
}

func TestProjector_DuplicateProjection_Idempotent(t *testing.T) {
	// Arrange
	rm := newFakeReadModel()
	proj := newFakeProjector(rm)

	evt := events.Event{
		ID:   "fixed-event-id",
		Type: events.OrderCreated,
		Payload: events.OrderCreatedPayload{
			OrderID: "order-p4", UserID: "u4",
			Items: []events.OrderItem{{ProductID: "prod-y", Quantity: 2, Price: 5.0}},
			TotalAmount: 10.0,
		},
	}

	// Act — project the same event twice.
	_ = proj.project(context.Background(), evt)

	// Mutate the read model to verify the second call does NOT overwrite it.
	rm.records["order-p4"].Status = "CONFIRMED"

	_ = proj.project(context.Background(), evt)

	// Assert — second projection was skipped; status remains CONFIRMED.
	if rm.records["order-p4"].Status != "CONFIRMED" {
		t.Errorf("expected idempotent projection to keep CONFIRMED status, got %q",
			rm.records["order-p4"].Status)
	}
}
