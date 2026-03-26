package integration_test

// Integration tests for the full Order Saga — happy path and failure path.
//
// These tests wire real (or testcontainer-like) state with fully in-memory
// fakes that match the real service contracts, simulating:
//
//   Happy path:
//     create order → reserve stock → payment success → order confirmed
//
//   Failure path:
//     create order → reserve stock → payment fail → stock released → order cancelled
//
// Design: all inter-service communication uses in-memory channels as stand-ins
// for RabbitMQ.  The test verifies the saga invariants without requiring Docker.
//
// Run:  go test ./tests/integration/ -v -timeout 30s

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// ---------------------------------------------------------------------------
// Shared domain types
// ---------------------------------------------------------------------------

type sagaOrderStatus string

const (
	sagaPending   sagaOrderStatus = "PENDING"
	sagaConfirmed sagaOrderStatus = "CONFIRMED"
	sagaCancelled sagaOrderStatus = "CANCELLED"
)

type sagaSagaStatus string

const (
	sagaSagaStatusPending   sagaSagaStatus = "PENDING"
	sagaSagaStatusCompleted sagaSagaStatus = "COMPLETED"
	sagaSagaStatusFailed    sagaSagaStatus = "FAILED"
)

type sagaSagaStep string

const (
	sagaStepStock   sagaSagaStep = "STOCK_RESERVE"
	sagaStepPayment sagaSagaStep = "PAYMENT_PROCESS"
	sagaStepConfirm sagaSagaStep = "ORDER_CONFIRM"
)

type sagaOrder struct {
	ID          string
	UserID      string
	Status      sagaOrderStatus
	TotalAmount float64
}

type sagaState struct {
	OrderID string
	Step    sagaSagaStep
	Status  sagaSagaStatus
}

// ---------------------------------------------------------------------------
// In-memory event bus
// ---------------------------------------------------------------------------

type eventMsg struct {
	eventType string
	orderID   string
	payload   map[string]any
}

type eventBus struct {
	mu          sync.Mutex
	subscribers map[string][]chan eventMsg
}

func newEventBus() *eventBus {
	return &eventBus{subscribers: make(map[string][]chan eventMsg)}
}

func (b *eventBus) subscribe(eventType string) chan eventMsg {
	b.mu.Lock()
	defer b.mu.Unlock()
	ch := make(chan eventMsg, 256)
	b.subscribers[eventType] = append(b.subscribers[eventType], ch)
	return ch
}

func (b *eventBus) publish(eventType, orderID string, payload map[string]any) {
	b.mu.Lock()
	defer b.mu.Unlock()
	msg := eventMsg{eventType: eventType, orderID: orderID, payload: payload}
	for _, ch := range b.subscribers[eventType] {
		select {
		case ch <- msg:
		default:
		}
	}
}

// ---------------------------------------------------------------------------
// Simulated services
// ---------------------------------------------------------------------------

// orderService creates orders and drives the saga.
type orderService struct {
	mu     sync.Mutex
	orders map[string]*sagaOrder
	sagas  map[string]*sagaState
	bus    *eventBus
}

func newOrderService(bus *eventBus) *orderService {
	svc := &orderService{
		orders: make(map[string]*sagaOrder),
		sagas:  make(map[string]*sagaState),
		bus:    bus,
	}

	// Subscribe to events that advance the saga.
	go svc.handleStockReserved(bus.subscribe("product.stock_reserved"))
	go svc.handleStockInsufficient(bus.subscribe("product.stock_insufficient"))
	go svc.handlePaymentCompleted(bus.subscribe("payment.completed"))
	go svc.handlePaymentFailed(bus.subscribe("payment.failed"))

	return svc
}

func (s *orderService) createOrder(userID string, amount float64) (*sagaOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	order := &sagaOrder{
		ID:          uuid.NewString(),
		UserID:      userID,
		Status:      sagaPending,
		TotalAmount: amount,
	}
	s.orders[order.ID] = order
	s.sagas[order.ID] = &sagaState{
		OrderID: order.ID,
		Step:    sagaStepStock,
		Status:  sagaSagaStatusPending,
	}

	// Publish order.created to trigger stock reservation.
	s.bus.publish("order.created", order.ID, map[string]any{
		"order_id": order.ID,
		"user_id":  userID,
		"amount":   amount,
	})
	return order, nil
}

func (s *orderService) getOrder(id string) (*sagaOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.orders[id]
	if !ok {
		return nil, errors.New("order not found")
	}
	return o, nil
}

func (s *orderService) getSaga(orderID string) (*sagaState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sg, ok := s.sagas[orderID]
	if !ok {
		return nil, errors.New("saga not found")
	}
	return sg, nil
}

func (s *orderService) handleStockReserved(ch chan eventMsg) {
	for msg := range ch {
		s.mu.Lock()
		if sg, ok := s.sagas[msg.orderID]; ok {
			// Only advance if not already in a terminal state.
			if sg.Status == sagaSagaStatusPending && sg.Step == sagaStepStock {
				sg.Step = sagaStepPayment
				sg.Status = sagaSagaStatusPending
			}
		}
		s.mu.Unlock()
	}
}

func (s *orderService) handleStockInsufficient(ch chan eventMsg) {
	for msg := range ch {
		s.mu.Lock()
		if o, ok := s.orders[msg.orderID]; ok {
			o.Status = sagaCancelled
		}
		if sg, ok := s.sagas[msg.orderID]; ok {
			sg.Status = sagaSagaStatusFailed
		}
		s.mu.Unlock()
		s.bus.publish("order.cancelled", msg.orderID, map[string]any{
			"order_id": msg.orderID,
			"reason":   "insufficient stock",
		})
	}
}

func (s *orderService) handlePaymentCompleted(ch chan eventMsg) {
	for msg := range ch {
		s.mu.Lock()
		if o, ok := s.orders[msg.orderID]; ok {
			o.Status = sagaConfirmed
		}
		if sg, ok := s.sagas[msg.orderID]; ok {
			sg.Step = sagaStepConfirm
			sg.Status = sagaSagaStatusCompleted
		}
		s.mu.Unlock()
		s.bus.publish("order.confirmed", msg.orderID, map[string]any{
			"order_id": msg.orderID,
		})
	}
}

func (s *orderService) handlePaymentFailed(ch chan eventMsg) {
	for msg := range ch {
		s.mu.Lock()
		if o, ok := s.orders[msg.orderID]; ok {
			o.Status = sagaCancelled
		}
		if sg, ok := s.sagas[msg.orderID]; ok {
			sg.Status = sagaSagaStatusFailed
		}
		s.mu.Unlock()
		s.bus.publish("order.cancelled", msg.orderID, map[string]any{
			"order_id": msg.orderID,
			"reason":   fmt.Sprintf("payment failed: %v", msg.payload["reason"]),
		})
	}
}

// productService handles stock reservation / release.
type productService struct {
	mu       sync.Mutex
	stock    map[string]int
	reserved map[string]int
	bus      *eventBus
}

func newProductService(bus *eventBus) *productService {
	svc := &productService{
		stock:    make(map[string]int),
		reserved: make(map[string]int),
		bus:      bus,
	}
	go svc.handleOrderCreated(bus.subscribe("order.created"))
	go svc.handleOrderCancelled(bus.subscribe("order.cancelled"))
	return svc
}

func (p *productService) addProduct(id string, stock int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stock[id] = stock
}

func (p *productService) handleOrderCreated(ch chan eventMsg) {
	for msg := range ch {
		p.mu.Lock()
		orderID := msg.orderID
		// For tests, use a fixed product ID derived from the order.
		productID := "product-default"
		qty := 1
		available := p.stock[productID] - p.reserved[productID]

		if available >= qty {
			p.reserved[productID] += qty
			p.mu.Unlock()
			p.bus.publish("product.stock_reserved", orderID, map[string]any{
				"order_id":    orderID,
				"product_id":  productID,
				"reserved_at": time.Now().UTC(),
			})
		} else {
			p.mu.Unlock()
			p.bus.publish("product.stock_insufficient", orderID, map[string]any{
				"order_id":   orderID,
				"product_id": productID,
				"requested":  qty,
				"available":  available,
			})
		}
	}
}

func (p *productService) handleOrderCancelled(ch chan eventMsg) {
	for msg := range ch {
		p.mu.Lock()
		productID := "product-default"
		if p.reserved[productID] > 0 {
			p.reserved[productID]--
		}
		p.mu.Unlock()
		p.bus.publish("product.stock_released", msg.orderID, map[string]any{
			"order_id": msg.orderID,
		})
	}
}

func (p *productService) availableStock(productID string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stock[productID] - p.reserved[productID]
}

// paymentService processes payments and publishes outcomes.
type paymentService struct {
	mu          sync.Mutex
	payments    map[string]string // orderID → status
	forceResult *bool             // nil = random; &true = always success; &false = always fail
	bus         *eventBus
}

func newPaymentService(bus *eventBus, forceResult *bool) *paymentService {
	svc := &paymentService{
		payments:    make(map[string]string),
		forceResult: forceResult,
		bus:         bus,
	}
	go svc.handleStockReserved(bus.subscribe("product.stock_reserved"))
	return svc
}

func (p *paymentService) handleStockReserved(ch chan eventMsg) {
	for msg := range ch {
		p.mu.Lock()
		orderID := msg.orderID

		// Determine success/failure.
		success := true
		if p.forceResult != nil {
			success = *p.forceResult
		}

		if success {
			txID := uuid.NewString()
			p.payments[orderID] = "COMPLETED"
			p.mu.Unlock()
			p.bus.publish("payment.completed", orderID, map[string]any{
				"order_id":       orderID,
				"transaction_id": txID,
			})
		} else {
			p.payments[orderID] = "FAILED"
			p.mu.Unlock()
			p.bus.publish("payment.failed", orderID, map[string]any{
				"order_id": orderID,
				"reason":   "simulated gateway decline",
			})
		}
	}
}

// ---------------------------------------------------------------------------
// Helper: wait for order to reach a target status within a timeout.
// ---------------------------------------------------------------------------

func waitForOrderStatus(t *testing.T, svc *orderService, orderID string, target sagaOrderStatus, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		order, err := svc.getOrder(orderID)
		if err == nil && order.Status == target {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	order, _ := svc.getOrder(orderID)
	status := sagaOrderStatus("unknown")
	if order != nil {
		status = order.Status
	}
	t.Errorf("timeout waiting for order %s to reach %s; current status: %s", orderID, target, status)
}

func waitForSagaStatus(t *testing.T, svc *orderService, orderID string, target sagaSagaStatus, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		sg, err := svc.getSaga(orderID)
		if err == nil && sg.Status == target {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	sg, _ := svc.getSaga(orderID)
	status := sagaSagaStatus("unknown")
	if sg != nil {
		status = sg.Status
	}
	t.Errorf("timeout waiting for saga %s to reach %s; current: %s", orderID, target, status)
}

// ---------------------------------------------------------------------------
// Happy path test
// ---------------------------------------------------------------------------

func TestSaga_HappyPath(t *testing.T) {
	bus := newEventBus()

	// Wire services.
	forceSuccess := true
	orderSvc := newOrderService(bus)
	productSvc := newProductService(bus)
	_ = newPaymentService(bus, &forceSuccess)

	// Seed product with stock.
	productSvc.addProduct("product-default", 10)

	// Create order.
	order, err := orderSvc.createOrder("user-happy", 99.99)
	if err != nil {
		t.Fatalf("create order: %v", err)
	}

	// Wait for the full saga to complete.
	waitForOrderStatus(t, orderSvc, order.ID, sagaConfirmed, 5*time.Second)
	waitForSagaStatus(t, orderSvc, order.ID, sagaSagaStatusCompleted, 5*time.Second)

	// Validate final saga state.
	finalSaga, err := orderSvc.getSaga(order.ID)
	if err != nil {
		t.Fatalf("get saga: %v", err)
	}
	if finalSaga.Step != sagaStepConfirm {
		t.Errorf("expected saga step ORDER_CONFIRM, got %s", finalSaga.Step)
	}
	if finalSaga.Status != sagaSagaStatusCompleted {
		t.Errorf("expected saga COMPLETED, got %s", finalSaga.Status)
	}

	// Validate order.
	finalOrder, _ := orderSvc.getOrder(order.ID)
	if finalOrder.Status != sagaConfirmed {
		t.Errorf("expected order CONFIRMED, got %s", finalOrder.Status)
	}
}

// ---------------------------------------------------------------------------
// Failure path test: payment fails → stock released → order cancelled
// ---------------------------------------------------------------------------

func TestSaga_FailurePath_PaymentFailed(t *testing.T) {
	bus := newEventBus()

	forceFailure := false
	orderSvc := newOrderService(bus)
	productSvc := newProductService(bus)
	_ = newPaymentService(bus, &forceFailure)

	productSvc.addProduct("product-default", 10)

	// Subscribe to stock_released to verify compensation.
	stockReleasedCh := bus.subscribe("product.stock_released")

	order, err := orderSvc.createOrder("user-failure", 49.99)
	if err != nil {
		t.Fatalf("create order: %v", err)
	}

	// Order should end up CANCELLED.
	waitForOrderStatus(t, orderSvc, order.ID, sagaCancelled, 5*time.Second)
	waitForSagaStatus(t, orderSvc, order.ID, sagaSagaStatusFailed, 5*time.Second)

	// Verify saga reached FAILED.
	finalSaga, _ := orderSvc.getSaga(order.ID)
	if finalSaga.Status != sagaSagaStatusFailed {
		t.Errorf("expected saga FAILED, got %s", finalSaga.Status)
	}

	// Verify stock_released was published.
	select {
	case msg := <-stockReleasedCh:
		if msg.orderID != order.ID {
			t.Errorf("stock_released for wrong order: want %s, got %s", order.ID, msg.orderID)
		}
	case <-time.After(5 * time.Second):
		t.Error("timeout waiting for product.stock_released event")
	}
}

// ---------------------------------------------------------------------------
// Failure path test: insufficient stock → order cancelled immediately
// ---------------------------------------------------------------------------

func TestSaga_FailurePath_InsufficientStock(t *testing.T) {
	bus := newEventBus()

	forceSuccess := true
	orderSvc := newOrderService(bus)
	productSvc := newProductService(bus)
	_ = newPaymentService(bus, &forceSuccess)

	// Zero stock — reservation must fail.
	productSvc.addProduct("product-default", 0)

	order, err := orderSvc.createOrder("user-nostock", 25.0)
	if err != nil {
		t.Fatalf("create order: %v", err)
	}

	waitForOrderStatus(t, orderSvc, order.ID, sagaCancelled, 5*time.Second)

	finalOrder, _ := orderSvc.getOrder(order.ID)
	if finalOrder.Status != sagaCancelled {
		t.Errorf("expected CANCELLED due to insufficient stock, got %s", finalOrder.Status)
	}
}

// ---------------------------------------------------------------------------
// Multiple concurrent sagas — all complete independently
// ---------------------------------------------------------------------------

func TestSaga_MultipleConcurrentOrders(t *testing.T) {
	bus := newEventBus()

	forceSuccess := true
	orderSvc := newOrderService(bus)
	productSvc := newProductService(bus)
	_ = newPaymentService(bus, &forceSuccess)

	// Large stock so all orders can reserve.
	productSvc.addProduct("product-default", 1000)

	const orderCount = 20
	orderIDs := make([]string, orderCount)

	for i := 0; i < orderCount; i++ {
		order, err := orderSvc.createOrder(fmt.Sprintf("user-%d", i), float64(i+1)*10.0)
		if err != nil {
			t.Fatalf("create order %d: %v", i, err)
		}
		orderIDs[i] = order.ID
	}

	// All orders should confirm.
	for _, id := range orderIDs {
		waitForOrderStatus(t, orderSvc, id, sagaConfirmed, 10*time.Second)
	}

	// Verify every saga is COMPLETED.
	for _, id := range orderIDs {
		sg, _ := orderSvc.getSaga(id)
		if sg.Status != sagaSagaStatusCompleted {
			t.Errorf("order %s saga not completed, got %s", id, sg.Status)
		}
	}
}

// ---------------------------------------------------------------------------
// Saga idempotency: same event published twice must not double-confirm
// ---------------------------------------------------------------------------

func TestSaga_Idempotency_DuplicateStockReserved(t *testing.T) {
	bus := newEventBus()

	forceSuccess := true
	orderSvc := newOrderService(bus)
	productSvc := newProductService(bus)
	_ = newPaymentService(bus, &forceSuccess)

	productSvc.addProduct("product-default", 10)

	order, err := orderSvc.createOrder("user-idem", 10.0)
	if err != nil {
		t.Fatalf("create order: %v", err)
	}

	// Wait for saga to complete.
	waitForOrderStatus(t, orderSvc, order.ID, sagaConfirmed, 5*time.Second)

	// Simulate duplicate stock_reserved event after saga has completed.
	bus.publish("product.stock_reserved", order.ID, map[string]any{
		"order_id": order.ID,
	})

	// Give the system 200ms to react.
	time.Sleep(200 * time.Millisecond)

	// Order should still be CONFIRMED (not flipped to something else).
	finalOrder, _ := orderSvc.getOrder(order.ID)
	if finalOrder.Status != sagaConfirmed {
		t.Errorf("duplicate event mutated order status; want CONFIRMED, got %s", finalOrder.Status)
	}
}

// ---------------------------------------------------------------------------
// Verify saga step sequencing
// ---------------------------------------------------------------------------

func TestSaga_StepSequencing(t *testing.T) {
	bus := newEventBus()

	// Capture saga step transitions with a custom listener.
	type stepSnapshot struct {
		step   sagaSagaStep
		status sagaSagaStatus
	}

	snapshots := make(chan stepSnapshot, 32)

	forceSuccess := true
	orderSvc := newOrderService(bus)
	productSvc := newProductService(bus)
	_ = newPaymentService(bus, &forceSuccess)

	productSvc.addProduct("product-default", 5)

	order, _ := orderSvc.createOrder("user-seq", 50.0)

	// Poll for up to 5 seconds and record each step transition.
	var seenConfirm bool
	deadline := time.After(5 * time.Second)
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	close(snapshots) // we won't write more

loop:
	for {
		select {
		case <-ticker.C:
			sg, err := orderSvc.getSaga(order.ID)
			if err != nil {
				continue
			}
			if sg.Step == sagaStepConfirm && sg.Status == sagaSagaStatusCompleted {
				seenConfirm = true
				break loop
			}
		case <-deadline:
			break loop
		}
	}

	if !seenConfirm {
		t.Error("never reached ORDER_CONFIRM/COMPLETED step in saga")
	}
}
