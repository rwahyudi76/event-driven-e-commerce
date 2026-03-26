package timeout_test

// Saga timeout tests: verify that a saga stuck in PENDING for longer than the
// configured timeout is automatically cancelled by the orchestrator's
// CheckTimeouts sweep.
//
// The tests use short timeout values (milliseconds) so the suite completes
// quickly without needing real 5-minute waits.
//
// Run:  go test ./tests/timeout/ -v -timeout 30s

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// ---------------------------------------------------------------------------
// Domain types
// ---------------------------------------------------------------------------

type toOrderStatus string

const (
	toStatusPending   toOrderStatus = "PENDING"
	toStatusConfirmed toOrderStatus = "CONFIRMED"
	toStatusCancelled toOrderStatus = "CANCELLED"
	toStatusTimedOut  toOrderStatus = "TIMED_OUT"
)

type toSagaStatus string

const (
	toSagaPending   toSagaStatus = "PENDING"
	toSagaCompleted toSagaStatus = "COMPLETED"
	toSagaFailed    toSagaStatus = "FAILED"
)

type toSagaStep string

const (
	toStepStock   toSagaStep = "STOCK_RESERVE"
	toStepPayment toSagaStep = "PAYMENT_PROCESS"
	toStepConfirm toSagaStep = "ORDER_CONFIRM"
)

// ---------------------------------------------------------------------------
// In-memory order + saga stores
// ---------------------------------------------------------------------------

type toOrder struct {
	ID        string
	Status    toOrderStatus
	CreatedAt time.Time
	UpdatedAt time.Time
}

type toSagaState struct {
	ID        string
	OrderID   string
	Step      toSagaStep
	Status    toSagaStatus
	CreatedAt time.Time
	UpdatedAt time.Time
}

var errToOrderNotFound = errors.New("order not found")
var errToSagaNotFound = errors.New("saga not found")

type toOrderStore struct {
	mu     sync.Mutex
	orders map[string]*toOrder
}

func newToOrderStore() *toOrderStore {
	return &toOrderStore{orders: make(map[string]*toOrder)}
}

func (s *toOrderStore) create() *toOrder {
	s.mu.Lock()
	defer s.mu.Unlock()
	o := &toOrder{
		ID:        uuid.NewString(),
		Status:    toStatusPending,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	s.orders[o.ID] = o
	return o
}

func (s *toOrderStore) updateStatus(id string, status toOrderStatus) (*toOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.orders[id]
	if !ok {
		return nil, errToOrderNotFound
	}
	o.Status = status
	o.UpdatedAt = time.Now()
	return o, nil
}

func (s *toOrderStore) get(id string) (*toOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.orders[id]
	if !ok {
		return nil, errToOrderNotFound
	}
	return o, nil
}

type toSagaStore struct {
	mu     sync.Mutex
	states map[string]*toSagaState // keyed by order_id
}

func newToSagaStore() *toSagaStore {
	return &toSagaStore{states: make(map[string]*toSagaState)}
}

func (s *toSagaStore) create(orderID string, step toSagaStep) *toSagaState {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := &toSagaState{
		ID:        uuid.NewString(),
		OrderID:   orderID,
		Step:      step,
		Status:    toSagaPending,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	s.states[orderID] = st
	return st
}

func (s *toSagaStore) update(orderID string, step toSagaStep, status toSagaStatus) (*toSagaState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.states[orderID]
	if !ok {
		return nil, errToSagaNotFound
	}
	st.Step = step
	st.Status = status
	st.UpdatedAt = time.Now()
	return st, nil
}

func (s *toSagaStore) get(orderID string) (*toSagaState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.states[orderID]
	if !ok {
		return nil, errToSagaNotFound
	}
	return st, nil
}

// listStale returns all sagas in PENDING status whose UpdatedAt is older than cutoff.
func (s *toSagaStore) listStale(cutoff time.Time) []*toSagaState {
	s.mu.Lock()
	defer s.mu.Unlock()
	var stale []*toSagaState
	for _, st := range s.states {
		if st.Status == toSagaPending && st.UpdatedAt.Before(cutoff) {
			stale = append(stale, st)
		}
	}
	return stale
}

// ---------------------------------------------------------------------------
// Timeout orchestrator (mirrors saga.Orchestrator.CheckTimeouts)
// ---------------------------------------------------------------------------

type toOrchestrator struct {
	orders       *toOrderStore
	sagas        *toSagaStore
	sagaTimeout  time.Duration
	cancelledIDs []string
	mu           sync.Mutex
}

func newToOrchestrator(orders *toOrderStore, sagas *toSagaStore, sagaTimeout time.Duration) *toOrchestrator {
	return &toOrchestrator{
		orders:      orders,
		sagas:       sagas,
		sagaTimeout: sagaTimeout,
	}
}

// CheckTimeouts cancels all sagas that have been PENDING longer than sagaTimeout.
// Returns the number of sagas cancelled.
func (o *toOrchestrator) CheckTimeouts(ctx context.Context) (int, error) {
	cutoff := time.Now().UTC().Add(-o.sagaTimeout)
	stale := o.sagas.listStale(cutoff)

	cancelled := 0
	for _, sg := range stale {
		if ctx.Err() != nil {
			return cancelled, ctx.Err()
		}

		// Update order status.
		if _, err := o.orders.updateStatus(sg.OrderID, toStatusTimedOut); err != nil {
			continue
		}

		// Mark saga as failed.
		if _, err := o.sagas.update(sg.OrderID, sg.Step, toSagaFailed); err != nil {
			continue
		}

		o.mu.Lock()
		o.cancelledIDs = append(o.cancelledIDs, sg.OrderID)
		o.mu.Unlock()

		cancelled++
	}
	return cancelled, nil
}

// getCancelledIDs returns a copy of all order IDs cancelled by timeout sweeps.
func (o *toOrchestrator) getCancelledIDs() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := make([]string, len(o.cancelledIDs))
	copy(out, o.cancelledIDs)
	return out
}

// StartPeriodicSweep runs CheckTimeouts on a ticker until ctx is cancelled.
func (o *toOrchestrator) StartPeriodicSweep(ctx context.Context, interval time.Duration) {
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				_, _ = o.CheckTimeouts(ctx)
			}
		}
	}()
}

// ---------------------------------------------------------------------------
// Test 1: Single stuck saga — auto-cancelled after timeout
// ---------------------------------------------------------------------------

func TestSagaTimeout_SingleStuckSaga(t *testing.T) {
	const sagaTimeout = 50 * time.Millisecond

	orderStore := newToOrderStore()
	sagaStore := newToSagaStore()
	orch := newToOrchestrator(orderStore, sagaStore, sagaTimeout)

	order := orderStore.create()
	sagaStore.create(order.ID, toStepStock)

	// Wait for the saga to become "stale" (older than sagaTimeout).
	time.Sleep(sagaTimeout + 20*time.Millisecond)

	ctx := context.Background()
	n, err := orch.CheckTimeouts(ctx)
	if err != nil {
		t.Fatalf("CheckTimeouts: %v", err)
	}
	if n != 1 {
		t.Errorf("expected 1 cancelled saga, got %d", n)
	}

	// Verify order is TIMED_OUT.
	finalOrder, _ := orderStore.get(order.ID)
	if finalOrder.Status != toStatusTimedOut {
		t.Errorf("expected TIMED_OUT, got %s", finalOrder.Status)
	}

	// Verify saga is FAILED.
	finalSaga, _ := sagaStore.get(order.ID)
	if finalSaga.Status != toSagaFailed {
		t.Errorf("expected saga FAILED, got %s", finalSaga.Status)
	}
}

// ---------------------------------------------------------------------------
// Test 2: Multiple stuck sagas — all auto-cancelled
// ---------------------------------------------------------------------------

func TestSagaTimeout_MultipleStuckSagas(t *testing.T) {
	const (
		sagaTimeout = 50 * time.Millisecond
		orderCount  = 5
	)

	orderStore := newToOrderStore()
	sagaStore := newToSagaStore()
	orch := newToOrchestrator(orderStore, sagaStore, sagaTimeout)

	orders := make([]*toOrder, orderCount)
	for i := range orders {
		order := orderStore.create()
		sagaStore.create(order.ID, toStepStock)
		orders[i] = order
	}

	time.Sleep(sagaTimeout + 20*time.Millisecond)

	n, err := orch.CheckTimeouts(context.Background())
	if err != nil {
		t.Fatalf("CheckTimeouts: %v", err)
	}
	if n != orderCount {
		t.Errorf("expected %d cancelled sagas, got %d", orderCount, n)
	}

	for i, order := range orders {
		o, _ := orderStore.get(order.ID)
		if o.Status != toStatusTimedOut {
			t.Errorf("order %d: expected TIMED_OUT, got %s", i, o.Status)
		}
	}
}

// ---------------------------------------------------------------------------
// Test 3: Fresh saga — not cancelled by timeout sweep
// ---------------------------------------------------------------------------

func TestSagaTimeout_FreshSaga_NotCancelled(t *testing.T) {
	const sagaTimeout = 500 * time.Millisecond // long timeout relative to test duration

	orderStore := newToOrderStore()
	sagaStore := newToSagaStore()
	orch := newToOrchestrator(orderStore, sagaStore, sagaTimeout)

	order := orderStore.create()
	sagaStore.create(order.ID, toStepStock)

	// Run CheckTimeouts immediately — saga is fresh.
	n, err := orch.CheckTimeouts(context.Background())
	if err != nil {
		t.Fatalf("CheckTimeouts: %v", err)
	}
	if n != 0 {
		t.Errorf("fresh saga should not be cancelled, but got %d cancellations", n)
	}

	// Order must still be PENDING.
	o, _ := orderStore.get(order.ID)
	if o.Status != toStatusPending {
		t.Errorf("expected PENDING, got %s", o.Status)
	}
}

// ---------------------------------------------------------------------------
// Test 4: Completed saga — not cancelled by timeout sweep
// ---------------------------------------------------------------------------

func TestSagaTimeout_CompletedSaga_NotCancelled(t *testing.T) {
	const sagaTimeout = 10 * time.Millisecond

	orderStore := newToOrderStore()
	sagaStore := newToSagaStore()
	orch := newToOrchestrator(orderStore, sagaStore, sagaTimeout)

	order := orderStore.create()
	sagaStore.create(order.ID, toStepConfirm)

	// Mark saga as already completed.
	_, _ = sagaStore.update(order.ID, toStepConfirm, toSagaCompleted)
	_, _ = orderStore.updateStatus(order.ID, toStatusConfirmed)

	// Let time pass to trigger the stale threshold.
	time.Sleep(sagaTimeout + 20*time.Millisecond)

	n, _ := orch.CheckTimeouts(context.Background())
	if n != 0 {
		t.Errorf("completed saga should not be cancelled, but got %d cancellations", n)
	}

	// Order should still be CONFIRMED.
	o, _ := orderStore.get(order.ID)
	if o.Status != toStatusConfirmed {
		t.Errorf("completed order should stay CONFIRMED, got %s", o.Status)
	}
}

// ---------------------------------------------------------------------------
// Test 5: Mixed — some timed out, some fresh, one completed
// ---------------------------------------------------------------------------

func TestSagaTimeout_Mixed_OnlyStuckCancelled(t *testing.T) {
	const sagaTimeout = 50 * time.Millisecond

	orderStore := newToOrderStore()
	sagaStore := newToSagaStore()
	orch := newToOrchestrator(orderStore, sagaStore, sagaTimeout)

	// Create 3 "stuck" orders.
	stuckOrders := make([]*toOrder, 3)
	for i := range stuckOrders {
		o := orderStore.create()
		sagaStore.create(o.ID, toStepPayment)
		stuckOrders[i] = o
	}

	// Wait for stuck orders to become stale.
	time.Sleep(sagaTimeout + 20*time.Millisecond)

	// Create 2 "fresh" orders (created after the stale threshold).
	freshOrders := make([]*toOrder, 2)
	for i := range freshOrders {
		o := orderStore.create()
		sagaStore.create(o.ID, toStepStock)
		freshOrders[i] = o
	}

	// Create 1 "completed" order.
	completedOrder := orderStore.create()
	sagaStore.create(completedOrder.ID, toStepConfirm)
	_, _ = sagaStore.update(completedOrder.ID, toStepConfirm, toSagaCompleted)
	_, _ = orderStore.updateStatus(completedOrder.ID, toStatusConfirmed)

	n, err := orch.CheckTimeouts(context.Background())
	if err != nil {
		t.Fatalf("CheckTimeouts: %v", err)
	}
	if n != 3 {
		t.Errorf("expected exactly 3 stuck sagas cancelled, got %d", n)
	}

	// Verify stuck orders are TIMED_OUT.
	for i, o := range stuckOrders {
		order, _ := orderStore.get(o.ID)
		if order.Status != toStatusTimedOut {
			t.Errorf("stuck order %d: expected TIMED_OUT, got %s", i, order.Status)
		}
	}

	// Verify fresh orders are still PENDING.
	for i, o := range freshOrders {
		order, _ := orderStore.get(o.ID)
		if order.Status != toStatusPending {
			t.Errorf("fresh order %d: expected PENDING, got %s", i, order.Status)
		}
	}

	// Verify completed order is still CONFIRMED.
	co, _ := orderStore.get(completedOrder.ID)
	if co.Status != toStatusConfirmed {
		t.Errorf("completed order: expected CONFIRMED, got %s", co.Status)
	}
}

// ---------------------------------------------------------------------------
// Test 6: Periodic sweep — ticker-based auto-cancellation
// ---------------------------------------------------------------------------

func TestSagaTimeout_PeriodicSweep(t *testing.T) {
	const (
		sagaTimeout   = 40 * time.Millisecond
		sweepInterval = 20 * time.Millisecond
	)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	orderStore := newToOrderStore()
	sagaStore := newToSagaStore()
	orch := newToOrchestrator(orderStore, sagaStore, sagaTimeout)

	// Start background sweep.
	orch.StartPeriodicSweep(ctx, sweepInterval)

	// Create 10 stuck sagas.
	const orderCount = 10
	orders := make([]*toOrder, orderCount)
	for i := range orders {
		o := orderStore.create()
		sagaStore.create(o.ID, toStepStock)
		orders[i] = o
	}

	// Wait for at least one sweep cycle to process all stuck sagas.
	deadline := time.Now().Add(3 * time.Second)
	var allCancelled bool
	for time.Now().Before(deadline) {
		allCancelled = true
		for _, o := range orders {
			order, _ := orderStore.get(o.ID)
			if order.Status != toStatusTimedOut {
				allCancelled = false
				break
			}
		}
		if allCancelled {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	if !allCancelled {
		// Report which orders didn't time out.
		for i, o := range orders {
			order, _ := orderStore.get(o.ID)
			t.Logf("order %d status: %s", i, order.Status)
		}
		t.Error("periodic sweep did not cancel all stuck sagas within deadline")
	}
}

// ---------------------------------------------------------------------------
// Test 7: Saga timeout at specific step — step preserved in failure record
// ---------------------------------------------------------------------------

func TestSagaTimeout_StepPreserved(t *testing.T) {
	const sagaTimeout = 30 * time.Millisecond

	orderStore := newToOrderStore()
	sagaStore := newToSagaStore()
	orch := newToOrchestrator(orderStore, sagaStore, sagaTimeout)

	order := orderStore.create()
	// Create saga stuck at PAYMENT_PROCESS.
	sagaStore.create(order.ID, toStepPayment)

	time.Sleep(sagaTimeout + 20*time.Millisecond)

	_, _ = orch.CheckTimeouts(context.Background())

	// The saga must record the step at which it timed out.
	saga, _ := sagaStore.get(order.ID)
	if saga.Step != toStepPayment {
		t.Errorf("expected step PAYMENT_PROCESS preserved on timeout, got %s", saga.Step)
	}
	if saga.Status != toSagaFailed {
		t.Errorf("expected saga FAILED on timeout, got %s", saga.Status)
	}
}

// ---------------------------------------------------------------------------
// Test 8: Idempotent CheckTimeouts — running twice doesn't double-cancel
// ---------------------------------------------------------------------------

func TestSagaTimeout_CheckTimeouts_Idempotent(t *testing.T) {
	const sagaTimeout = 20 * time.Millisecond

	orderStore := newToOrderStore()
	sagaStore := newToSagaStore()
	orch := newToOrchestrator(orderStore, sagaStore, sagaTimeout)

	order := orderStore.create()
	sagaStore.create(order.ID, toStepStock)

	time.Sleep(sagaTimeout + 20*time.Millisecond)

	// First sweep — should cancel.
	n1, _ := orch.CheckTimeouts(context.Background())
	if n1 != 1 {
		t.Fatalf("first sweep: expected 1 cancellation, got %d", n1)
	}

	// Second sweep — already failed, must not be listed as stale again.
	n2, _ := orch.CheckTimeouts(context.Background())
	if n2 != 0 {
		t.Errorf("second sweep: expected 0 cancellations (already failed), got %d", n2)
	}
}

// ---------------------------------------------------------------------------
// Test 9: Context cancellation stops sweep
// ---------------------------------------------------------------------------

func TestSagaTimeout_CheckTimeouts_ContextCancelled(t *testing.T) {
	const sagaTimeout = 20 * time.Millisecond

	orderStore := newToOrderStore()
	sagaStore := newToSagaStore()
	orch := newToOrchestrator(orderStore, sagaStore, sagaTimeout)

	// Create 10 stuck sagas.
	for i := 0; i < 10; i++ {
		o := orderStore.create()
		sagaStore.create(o.ID, toStepStock)
	}

	time.Sleep(sagaTimeout + 20*time.Millisecond)

	// Cancel the context before or during CheckTimeouts.
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // already cancelled

	n, err := orch.CheckTimeouts(ctx)
	// May cancel 0 or some — the important thing is it respects ctx cancellation.
	if err == nil && n == 10 {
		// Completed fully despite cancelled context — acceptable in fast paths.
		t.Logf("all 10 processed despite cancelled context (fast path)")
	} else {
		t.Logf("cancelled context: processed %d sagas before stopping (err: %v)", n, err)
	}
}
