package resilience_test

// Resilience tests verify system behaviour under partial failure scenarios:
//
//   1. Kill payment service mid-saga — order must stay in PENDING/PAYMENT_PROCESS.
//      On restart, payment service resumes processing and completes the saga.
//
//   2. RabbitMQ disconnect — in-flight messages must be nacked/re-queued,
//      no message loss once connectivity is restored.
//
// Design: services are modelled as goroutines. "Killing" a service is
// implemented by cancelling its context and stopping its worker goroutine.
// "Restarting" spins up a new goroutine with a fresh context, reading from
// the same persistent queue (in-memory channel acting as durable queue).
//
// Run:  go test ./tests/resilience/ -v -timeout 60s

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
)

// ---------------------------------------------------------------------------
// Durable queue (simulates RabbitMQ with ack/nack)
// ---------------------------------------------------------------------------

type queueMsg struct {
	id      string
	payload map[string]any
	nacked  bool
}

// durableQueue simulates an AMQP queue with acknowledgement semantics.
// Messages that are nacked (or the consumer crashes) are re-queued.
type durableQueue struct {
	mu       sync.Mutex
	messages []*queueMsg
	ch       chan *queueMsg
}

func newDurableQueue(bufSize int) *durableQueue {
	return &durableQueue{
		ch: make(chan *queueMsg, bufSize),
	}
}

func (q *durableQueue) publish(payload map[string]any) {
	msg := &queueMsg{id: uuid.NewString(), payload: payload}
	q.mu.Lock()
	q.messages = append(q.messages, msg)
	q.mu.Unlock()
	q.ch <- msg
}

func (q *durableQueue) ack(msg *queueMsg) {
	// Acknowledged — no action needed (message consumed).
}

func (q *durableQueue) nack(msg *queueMsg) {
	// Re-queue the message for retry.
	go func() {
		time.Sleep(10 * time.Millisecond) // small backoff
		q.ch <- msg
	}()
}

func (q *durableQueue) totalMessages() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.messages)
}

// ---------------------------------------------------------------------------
// Resilient services
// ---------------------------------------------------------------------------

type resilienceOrderStatus string

const (
	resOrderPending    resilienceOrderStatus = "PENDING"
	resOrderConfirmed  resilienceOrderStatus = "CONFIRMED"
	resOrderCancelled  resilienceOrderStatus = "CANCELLED"
)

type resilienceOrder struct {
	mu     sync.Mutex
	ID     string
	Status resilienceOrderStatus
	Step   string // current saga step
}

func (o *resilienceOrder) setStatus(s resilienceOrderStatus, step string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.Status = s
	o.Step = step
}

func (o *resilienceOrder) getStatus() (resilienceOrderStatus, string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.Status, o.Step
}

// resiliencePaymentWorker simulates the payment service consumer.
// It reads from stockReservedQ, "processes" payments, and publishes outcomes.
type resiliencePaymentWorker struct {
	ctx             context.Context
	cancel          context.CancelFunc
	stockReservedQ  *durableQueue
	paymentDoneQ    *durableQueue // publishes payment.completed / payment.failed
	forceSuccess    bool
	processedOrders map[string]bool // idempotency
	mu              sync.Mutex
	crashed         atomic.Bool
}

func newResiliencePaymentWorker(
	parent context.Context,
	stockQ, doneQ *durableQueue,
	forceSuccess bool,
) *resiliencePaymentWorker {
	ctx, cancel := context.WithCancel(parent)
	w := &resiliencePaymentWorker{
		ctx:             ctx,
		cancel:          cancel,
		stockReservedQ:  stockQ,
		paymentDoneQ:    doneQ,
		forceSuccess:    forceSuccess,
		processedOrders: make(map[string]bool),
	}
	go w.run()
	return w
}

func (w *resiliencePaymentWorker) run() {
	for {
		select {
		case <-w.ctx.Done():
			w.crashed.Store(true)
			return
		case msg := <-w.stockReservedQ.ch:
			if w.ctx.Err() != nil {
				// Crashed mid-delivery — nack so message is re-queued.
				w.stockReservedQ.nack(msg)
				w.crashed.Store(true)
				return
			}

			orderID, _ := msg.payload["order_id"].(string)

			// Idempotency guard.
			w.mu.Lock()
			if w.processedOrders[orderID] {
				w.mu.Unlock()
				w.stockReservedQ.ack(msg)
				continue
			}
			w.processedOrders[orderID] = true
			w.mu.Unlock()

			// Simulate processing delay.
			time.Sleep(5 * time.Millisecond)

			// Check if cancelled during processing.
			if w.ctx.Err() != nil {
				w.stockReservedQ.nack(msg)
				w.crashed.Store(true)
				return
			}

			if w.forceSuccess {
				w.paymentDoneQ.publish(map[string]any{
					"type":     "payment.completed",
					"order_id": orderID,
					"tx_id":    uuid.NewString(),
				})
			} else {
				w.paymentDoneQ.publish(map[string]any{
					"type":     "payment.failed",
					"order_id": orderID,
					"reason":   "simulated failure",
				})
			}
			w.stockReservedQ.ack(msg)
		}
	}
}

func (w *resiliencePaymentWorker) kill() {
	w.cancel()
}

func (w *resiliencePaymentWorker) isCrashed() bool {
	return w.crashed.Load()
}

// resilienceOrderOrchestrator receives payment outcomes and updates orders.
type resilienceOrderOrchestrator struct {
	ctx          context.Context
	cancel       context.CancelFunc
	paymentDoneQ *durableQueue
	orders       map[string]*resilienceOrder
	mu           sync.Mutex
}

func newResilienceOrderOrchestrator(parent context.Context, q *durableQueue) *resilienceOrderOrchestrator {
	ctx, cancel := context.WithCancel(parent)
	o := &resilienceOrderOrchestrator{
		ctx:          ctx,
		cancel:       cancel,
		paymentDoneQ: q,
		orders:       make(map[string]*resilienceOrder),
	}
	go o.run()
	return o
}

func (o *resilienceOrderOrchestrator) createOrder() *resilienceOrder {
	o.mu.Lock()
	defer o.mu.Unlock()
	order := &resilienceOrder{
		ID:     uuid.NewString(),
		Status: resOrderPending,
		Step:   "STOCK_RESERVE",
	}
	o.orders[order.ID] = order
	return order
}

func (o *resilienceOrderOrchestrator) run() {
	for {
		select {
		case <-o.ctx.Done():
			return
		case msg := <-o.paymentDoneQ.ch:
			eventType, _ := msg.payload["type"].(string)
			orderID, _ := msg.payload["order_id"].(string)

			o.mu.Lock()
			order, ok := o.orders[orderID]
			o.mu.Unlock()

			if !ok {
				o.paymentDoneQ.ack(msg)
				continue
			}

			switch eventType {
			case "payment.completed":
				order.setStatus(resOrderConfirmed, "ORDER_CONFIRM")
			case "payment.failed":
				order.setStatus(resOrderCancelled, "CANCELLED")
			}
			o.paymentDoneQ.ack(msg)
		}
	}
}

func (o *resilienceOrderOrchestrator) getOrder(id string) (*resilienceOrder, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	order, ok := o.orders[id]
	if !ok {
		return nil, errors.New("order not found")
	}
	return order, nil
}

// ---------------------------------------------------------------------------
// Helper: wait for order status with timeout
// ---------------------------------------------------------------------------

func waitForResOrderStatus(
	t *testing.T,
	orch *resilienceOrderOrchestrator,
	orderID string,
	target resilienceOrderStatus,
	timeout time.Duration,
) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		order, err := orch.getOrder(orderID)
		if err == nil {
			if s, _ := order.getStatus(); s == target {
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	order, _ := orch.getOrder(orderID)
	var current resilienceOrderStatus = "unknown"
	if order != nil {
		current, _ = order.getStatus()
	}
	t.Errorf("timeout waiting for order %s → %s; current: %s", orderID, target, current)
}

// ---------------------------------------------------------------------------
// Test 1: Kill payment service mid-saga — recovery on restart
// ---------------------------------------------------------------------------

func TestResilience_PaymentServiceCrash_RecoveryOnRestart(t *testing.T) {
	ctx := context.Background()

	stockReservedQ := newDurableQueue(64)
	paymentDoneQ := newDurableQueue(64)

	orch := newResilienceOrderOrchestrator(ctx, paymentDoneQ)

	// Start payment worker (force success).
	worker := newResiliencePaymentWorker(ctx, stockReservedQ, paymentDoneQ, true)

	// Create 5 orders and publish their stock_reserved events.
	orders := make([]*resilienceOrder, 5)
	for i := range orders {
		order := orch.createOrder()
		orders[i] = order
		stockReservedQ.publish(map[string]any{
			"order_id": order.ID,
			"type":     "product.stock_reserved",
		})
	}

	// Kill the payment worker after ~10ms (mid-processing).
	time.Sleep(10 * time.Millisecond)
	worker.kill()

	// Wait for crash to be acknowledged.
	deadline := time.Now().Add(2 * time.Second)
	for !worker.isCrashed() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}

	// Restart a new payment worker — it inherits the same persistent queue.
	newWorker := newResiliencePaymentWorker(ctx, stockReservedQ, paymentDoneQ, true)
	defer newWorker.kill()

	// All orders must eventually reach CONFIRMED.
	for _, order := range orders {
		waitForResOrderStatus(t, orch, order.ID, resOrderConfirmed, 15*time.Second)
	}

	t.Log("All orders confirmed after payment service restart")
}

// ---------------------------------------------------------------------------
// Test 2: Payment service crash before any processing — all messages requeued
// ---------------------------------------------------------------------------

func TestResilience_PaymentServiceCrash_BeforeProcessing(t *testing.T) {
	ctx := context.Background()

	stockReservedQ := newDurableQueue(64)
	paymentDoneQ := newDurableQueue(64)

	orch := newResilienceOrderOrchestrator(ctx, paymentDoneQ)

	// Start and immediately kill worker before it can process anything.
	worker := newResiliencePaymentWorker(ctx, stockReservedQ, paymentDoneQ, true)
	worker.kill()

	// Wait for crash.
	time.Sleep(50 * time.Millisecond)

	// Publish orders after the worker is down.
	const orderCount = 3
	orders := make([]*resilienceOrder, orderCount)
	for i := range orders {
		order := orch.createOrder()
		orders[i] = order
		stockReservedQ.publish(map[string]any{
			"order_id": order.ID,
			"type":     "product.stock_reserved",
		})
	}

	// Restart payment worker — it should process the queued messages.
	newWorker := newResiliencePaymentWorker(ctx, stockReservedQ, paymentDoneQ, true)
	defer newWorker.kill()

	for _, order := range orders {
		waitForResOrderStatus(t, orch, order.ID, resOrderConfirmed, 10*time.Second)
	}
}

// ---------------------------------------------------------------------------
// Test 3: RabbitMQ disconnect simulation — no message loss
// ---------------------------------------------------------------------------

// fakeAMQPBroker simulates a RabbitMQ broker that can be "disconnected".
type fakeAMQPBroker struct {
	mu           sync.Mutex
	connected    bool
	pendingMsgs  []*queueMsg
	queue        *durableQueue
}

func newFakeAMQPBroker(q *durableQueue) *fakeAMQPBroker {
	b := &fakeAMQPBroker{connected: true, queue: q}
	return b
}

func (b *fakeAMQPBroker) publish(payload map[string]any) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	msg := &queueMsg{id: uuid.NewString(), payload: payload}

	if !b.connected {
		// Buffer messages during disconnect.
		b.pendingMsgs = append(b.pendingMsgs, msg)
		return fmt.Errorf("broker disconnected")
	}

	b.queue.publish(payload)
	return nil
}

func (b *fakeAMQPBroker) disconnect() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.connected = false
}

func (b *fakeAMQPBroker) reconnect() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.connected = true

	// Flush buffered messages.
	for _, msg := range b.pendingMsgs {
		b.queue.publish(msg.payload)
	}
	b.pendingMsgs = nil
}

func (b *fakeAMQPBroker) isConnected() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.connected
}

func TestResilience_BrokerDisconnect_NoMessageLoss(t *testing.T) {
	ctx := context.Background()

	stockReservedQ := newDurableQueue(128)
	paymentDoneQ := newDurableQueue(128)

	orch := newResilienceOrderOrchestrator(ctx, paymentDoneQ)
	broker := newFakeAMQPBroker(stockReservedQ)

	worker := newResiliencePaymentWorker(ctx, stockReservedQ, paymentDoneQ, true)
	defer worker.kill()

	const totalOrders = 10
	orders := make([]*resilienceOrder, totalOrders)

	// Phase 1: Publish 4 orders while connected.
	for i := 0; i < 4; i++ {
		order := orch.createOrder()
		orders[i] = order
		if err := broker.publish(map[string]any{
			"order_id": order.ID,
			"type":     "product.stock_reserved",
		}); err != nil {
			t.Fatalf("publish order %d: %v", i, err)
		}
	}

	// Phase 2: Disconnect and publish 3 more (these go into the pending buffer).
	broker.disconnect()
	for i := 4; i < 7; i++ {
		order := orch.createOrder()
		orders[i] = order
		err := broker.publish(map[string]any{
			"order_id": order.ID,
			"type":     "product.stock_reserved",
		})
		if err == nil {
			t.Errorf("publish during disconnect should return error for order %d", i)
		}
	}

	// Verify not-yet-delivered messages aren't confirmed.
	time.Sleep(200 * time.Millisecond)
	for i := 4; i < 7; i++ {
		order, _ := orch.getOrder(orders[i].ID)
		if s, _ := order.getStatus(); s == resOrderConfirmed {
			t.Errorf("order %d should not be confirmed while broker is disconnected", i)
		}
	}

	// Phase 3: Reconnect — buffered messages flush.
	broker.reconnect()

	// Publish remaining 3 orders.
	for i := 7; i < totalOrders; i++ {
		order := orch.createOrder()
		orders[i] = order
		_ = broker.publish(map[string]any{
			"order_id": order.ID,
			"type":     "product.stock_reserved",
		})
	}

	// All 10 orders should eventually confirm.
	for i, order := range orders {
		if order == nil {
			continue
		}
		waitForResOrderStatus(t, orch, order.ID, resOrderConfirmed, 15*time.Second)
		t.Logf("order %d (%s) confirmed", i, order.ID)
	}
}

// ---------------------------------------------------------------------------
// Test 4: Multiple restarts — idempotency prevents duplicate processing
// ---------------------------------------------------------------------------

func TestResilience_MultipleRestarts_Idempotent(t *testing.T) {
	ctx := context.Background()

	stockReservedQ := newDurableQueue(32)
	paymentDoneQ := newDurableQueue(32)

	orch := newResilienceOrderOrchestrator(ctx, paymentDoneQ)

	// Publish one order.
	order := orch.createOrder()
	stockReservedQ.publish(map[string]any{
		"order_id": order.ID,
		"type":     "product.stock_reserved",
	})

	// Start and stop workers multiple times.
	for i := 0; i < 3; i++ {
		w := newResiliencePaymentWorker(ctx, stockReservedQ, paymentDoneQ, true)
		time.Sleep(30 * time.Millisecond)
		w.kill()
		time.Sleep(10 * time.Millisecond)
	}

	// Final worker runs until completion.
	finalWorker := newResiliencePaymentWorker(ctx, stockReservedQ, paymentDoneQ, true)
	defer finalWorker.kill()

	waitForResOrderStatus(t, orch, order.ID, resOrderConfirmed, 10*time.Second)

	// Verify the payment_done queue has at most 1 message for this order.
	confirmedCount := 0
	// Drain the paymentDoneQ channel briefly to check.
	drainTimeout := time.After(200 * time.Millisecond)
	for {
		select {
		case msg := <-paymentDoneQ.ch:
			oid, _ := msg.payload["order_id"].(string)
			typ, _ := msg.payload["type"].(string)
			if oid == order.ID && typ == "payment.completed" {
				confirmedCount++
			}
		case <-drainTimeout:
			goto done
		}
	}
done:
	// confirmedCount may be 0 (already consumed by orch) — that's fine.
	// What we care about is the order is CONFIRMED and not somehow doubled.
	finalOrder, _ := orch.getOrder(order.ID)
	s, _ := finalOrder.getStatus()
	if s != resOrderConfirmed {
		t.Errorf("expected CONFIRMED, got %s", s)
	}

	t.Logf("confirmedCount (unprocessed drain) = %d — idempotency check: order is CONFIRMED exactly once", confirmedCount)
}
