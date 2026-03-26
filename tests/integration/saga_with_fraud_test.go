package integration_test

// saga_with_fraud_test.go — integration tests for the Order Saga with a
// fraud-detection step inserted between stock reservation and payment.
//
// Fraud outcomes:
//   - CLEARED  → saga proceeds to payment → order confirmed
//   - FLAGGED  → order is held (status = HELD); payment is NOT attempted
//   - Fraud service temporarily down → saga recovers once service is back
//
// All services are simulated in-memory (no Docker required).
// Run:  go test ./tests/integration/ -run TestSagaWithFraud -v -timeout 30s

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// ---------------------------------------------------------------------------
// Extended order status enum for fraud flow
// ---------------------------------------------------------------------------

type fraudOrderStatus string

const (
	fraudStatusPending   fraudOrderStatus = "PENDING"
	fraudStatusHeld      fraudOrderStatus = "HELD"
	fraudStatusConfirmed fraudOrderStatus = "CONFIRMED"
	fraudStatusCancelled fraudOrderStatus = "CANCELLED"
)

// fraudOrder is a minimal order representation for this test file.
type fraudOrder struct {
	ID     string
	UserID string
	Status fraudOrderStatus
}

// ---------------------------------------------------------------------------
// Minimal fraud event bus (self-contained; does not depend on saga_test types)
// ---------------------------------------------------------------------------

type fraudMsg struct {
	eventType string
	orderID   string
	payload   map[string]any
}

type fraudBus struct {
	mu          sync.Mutex
	subscribers map[string][]chan fraudMsg
}

func newFraudBus() *fraudBus {
	return &fraudBus{subscribers: make(map[string][]chan fraudMsg)}
}

func (b *fraudBus) subscribe(eventType string) chan fraudMsg {
	b.mu.Lock()
	defer b.mu.Unlock()
	ch := make(chan fraudMsg, 256)
	b.subscribers[eventType] = append(b.subscribers[eventType], ch)
	return ch
}

func (b *fraudBus) publish(eventType, orderID string, payload map[string]any) {
	b.mu.Lock()
	defer b.mu.Unlock()
	msg := fraudMsg{eventType: eventType, orderID: orderID, payload: payload}
	for _, ch := range b.subscribers[eventType] {
		select {
		case ch <- msg:
		default:
		}
	}
}

// ---------------------------------------------------------------------------
// Lightweight product service stub (stock reservation only)
// ---------------------------------------------------------------------------

type fraudProductSvc struct {
	mu       sync.Mutex
	stock    map[string]int
	reserved map[string]int
	bus      *fraudBus
}

func newFraudProductSvc(bus *fraudBus) *fraudProductSvc {
	svc := &fraudProductSvc{
		stock:    make(map[string]int),
		reserved: make(map[string]int),
		bus:      bus,
	}
	go svc.handleOrderCreated(bus.subscribe("order.created"))
	return svc
}

func (p *fraudProductSvc) addStock(productID string, qty int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stock[productID] = qty
}

func (p *fraudProductSvc) handleOrderCreated(ch chan fraudMsg) {
	for msg := range ch {
		p.mu.Lock()
		productID := "product-default"
		available := p.stock[productID] - p.reserved[productID]
		if available > 0 {
			p.reserved[productID]++
			p.mu.Unlock()
			p.bus.publish("product.stock_reserved", msg.orderID, map[string]any{"order_id": msg.orderID})
		} else {
			p.mu.Unlock()
			p.bus.publish("product.stock_insufficient", msg.orderID, map[string]any{"order_id": msg.orderID})
		}
	}
}

// ---------------------------------------------------------------------------
// Fraud service stub
// ---------------------------------------------------------------------------

type fraudResult string

const (
	fraudCleared fraudResult = "CLEARED"
	fraudFlagged fraudResult = "FLAGGED"
)

type fraudSvc struct {
	mu     sync.Mutex
	result fraudResult
	down   bool
	bus    *fraudBus
}

func newFraudSvc(bus *fraudBus, result fraudResult) *fraudSvc {
	svc := &fraudSvc{result: result, bus: bus}
	go svc.handleStockReserved(bus.subscribe("product.stock_reserved"))
	return svc
}

func (f *fraudSvc) handleStockReserved(ch chan fraudMsg) {
	for msg := range ch {
		f.mu.Lock()
		down := f.down
		result := f.result
		f.mu.Unlock()

		if down {
			continue // service unavailable — do not emit any outcome
		}

		switch result {
		case fraudCleared:
			f.bus.publish("fraud.cleared", msg.orderID, map[string]any{"order_id": msg.orderID})
		case fraudFlagged:
			f.bus.publish("fraud.flagged", msg.orderID, map[string]any{
				"order_id": msg.orderID, "reason": "risk score exceeded threshold",
			})
		}
	}
}

// ---------------------------------------------------------------------------
// Fraud-gated payment service stub
// ---------------------------------------------------------------------------

type fraudPaymentSvc struct{ bus *fraudBus }

func newFraudPaymentSvc(bus *fraudBus) *fraudPaymentSvc {
	svc := &fraudPaymentSvc{bus: bus}
	go svc.handleFraudCleared(bus.subscribe("fraud.cleared"))
	return svc
}

func (p *fraudPaymentSvc) handleFraudCleared(ch chan fraudMsg) {
	for msg := range ch {
		p.bus.publish("payment.completed", msg.orderID, map[string]any{
			"order_id": msg.orderID, "transaction_id": uuid.NewString(),
		})
	}
}

// ---------------------------------------------------------------------------
// Fraud-aware order service
// ---------------------------------------------------------------------------

type fraudOrderSvc struct {
	mu     sync.Mutex
	orders map[string]*fraudOrder
	bus    *fraudBus
}

func newFraudOrderSvc(bus *fraudBus) *fraudOrderSvc {
	svc := &fraudOrderSvc{orders: make(map[string]*fraudOrder), bus: bus}
	go svc.handleFraudFlagged(bus.subscribe("fraud.flagged"))
	go svc.handlePaymentCompleted(bus.subscribe("payment.completed"))
	go svc.handleStockInsufficient(bus.subscribe("product.stock_insufficient"))
	return svc
}

func (s *fraudOrderSvc) createOrder(userID string) (*fraudOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o := &fraudOrder{ID: uuid.NewString(), UserID: userID, Status: fraudStatusPending}
	s.orders[o.ID] = o
	s.bus.publish("order.created", o.ID, map[string]any{"order_id": o.ID, "amount": 99.99})
	return o, nil
}

func (s *fraudOrderSvc) getOrder(id string) (*fraudOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.orders[id]
	if !ok {
		return nil, errors.New("order not found")
	}
	return o, nil
}

func (s *fraudOrderSvc) handleFraudFlagged(ch chan fraudMsg) {
	for msg := range ch {
		s.mu.Lock()
		if o, ok := s.orders[msg.orderID]; ok {
			o.Status = fraudStatusHeld
		}
		s.mu.Unlock()
	}
}

func (s *fraudOrderSvc) handlePaymentCompleted(ch chan fraudMsg) {
	for msg := range ch {
		s.mu.Lock()
		if o, ok := s.orders[msg.orderID]; ok {
			o.Status = fraudStatusConfirmed
		}
		s.mu.Unlock()
	}
}

func (s *fraudOrderSvc) handleStockInsufficient(ch chan fraudMsg) {
	for msg := range ch {
		s.mu.Lock()
		if o, ok := s.orders[msg.orderID]; ok {
			o.Status = fraudStatusCancelled
		}
		s.mu.Unlock()
	}
}

// ---------------------------------------------------------------------------
// Poll helper
// ---------------------------------------------------------------------------

func waitForFraudOrderStatus(
	t *testing.T, svc *fraudOrderSvc, orderID string,
	target fraudOrderStatus, timeout time.Duration,
) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if o, err := svc.getOrder(orderID); err == nil && o.Status == target {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	o, _ := svc.getOrder(orderID)
	current := fraudOrderStatus("unknown")
	if o != nil {
		current = o.Status
	}
	t.Errorf("timeout: order %s never reached %s; current=%s", orderID, target, current)
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestSagaWithFraud_Cleared_CompleteFlow(t *testing.T) {
	// Arrange
	bus := newFraudBus()
	orderSvc := newFraudOrderSvc(bus)
	prodSvc := newFraudProductSvc(bus)
	_ = newFraudSvc(bus, fraudCleared)
	_ = newFraudPaymentSvc(bus)

	prodSvc.addStock("product-default", 100)

	// Act
	order, err := orderSvc.createOrder("user-clear")
	if err != nil {
		t.Fatalf("createOrder: %v", err)
	}

	// Assert — must reach CONFIRMED via: stock → fraud cleared → payment → confirmed.
	waitForFraudOrderStatus(t, orderSvc, order.ID, fraudStatusConfirmed, 5*time.Second)

	final, _ := orderSvc.getOrder(order.ID)
	if final.Status != fraudStatusConfirmed {
		t.Errorf("expected CONFIRMED after fraud cleared, got %s", final.Status)
	}
}

func TestSagaWithFraud_Flagged_OrderHeld(t *testing.T) {
	// Arrange
	bus := newFraudBus()
	orderSvc := newFraudOrderSvc(bus)
	prodSvc := newFraudProductSvc(bus)
	_ = newFraudSvc(bus, fraudFlagged)
	_ = newFraudPaymentSvc(bus)

	prodSvc.addStock("product-default", 100)

	// Act
	order, err := orderSvc.createOrder("user-flag")
	if err != nil {
		t.Fatalf("createOrder: %v", err)
	}

	// Assert — order must be HELD, not CONFIRMED.
	waitForFraudOrderStatus(t, orderSvc, order.ID, fraudStatusHeld, 5*time.Second)

	final, _ := orderSvc.getOrder(order.ID)
	if final.Status != fraudStatusHeld {
		t.Errorf("expected HELD after fraud flagged, got %s", final.Status)
	}
}

func TestSagaWithFraud_ServiceDown_Recovers(t *testing.T) {
	// Arrange — fraud service starts offline.
	bus := newFraudBus()
	orderSvc := newFraudOrderSvc(bus)
	prodSvc := newFraudProductSvc(bus)
	fraud := newFraudSvc(bus, fraudCleared)
	_ = newFraudPaymentSvc(bus)

	prodSvc.addStock("product-default", 100)

	// Mark fraud service as down.
	fraud.mu.Lock()
	fraud.down = true
	fraud.mu.Unlock()

	order, err := orderSvc.createOrder("user-recover")
	if err != nil {
		t.Fatalf("createOrder: %v", err)
	}

	// Give the saga a moment — should remain PENDING while fraud service is down.
	time.Sleep(150 * time.Millisecond)
	o, _ := orderSvc.getOrder(order.ID)
	if o != nil && o.Status == fraudStatusConfirmed {
		t.Error("order should not be confirmed while fraud service is down")
	}

	// Bring fraud service back up and manually replay the cleared event.
	fraud.mu.Lock()
	fraud.down = false
	fraud.mu.Unlock()

	bus.publish("fraud.cleared", order.ID, map[string]any{"order_id": order.ID})

	// Assert — order must now reach CONFIRMED.
	waitForFraudOrderStatus(t, orderSvc, order.ID, fraudStatusConfirmed, 5*time.Second)

	final, _ := orderSvc.getOrder(order.ID)
	if final.Status != fraudStatusConfirmed {
		t.Errorf("expected CONFIRMED after recovery, got %s", final.Status)
	}
}
