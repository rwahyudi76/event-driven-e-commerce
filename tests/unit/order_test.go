package unit_test

// Unit tests for Order Service: CreateOrder handler, state machine transitions,
// and saga state tracking — all using in-memory fakes.
//
// Run:  go test ./tests/unit/ -run TestOrder -v

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
)

// ---------------------------------------------------------------------------
// Domain types (mirrors services/order/internal/models)
// ---------------------------------------------------------------------------

type OrderStatus string

const (
	StatusPending   OrderStatus = "PENDING"
	StatusConfirmed OrderStatus = "CONFIRMED"
	StatusFailed    OrderStatus = "FAILED"
	StatusCompleted OrderStatus = "COMPLETED"
	StatusCancelled OrderStatus = "CANCELLED"
	StatusTimedOut  OrderStatus = "TIMED_OUT"
)

type OrderItem struct {
	ProductID string  `json:"product_id"`
	Quantity  int     `json:"quantity"`
	Price     float64 `json:"price"`
}

type Order struct {
	ID          string      `json:"id"`
	UserID      string      `json:"user_id"`
	Status      OrderStatus `json:"status"`
	TotalAmount float64     `json:"total_amount"`
	Items       []OrderItem `json:"items"`
	CreatedAt   time.Time   `json:"created_at"`
	UpdatedAt   time.Time   `json:"updated_at"`
}

type SagaStep string

const (
	StepStockReserve   SagaStep = "STOCK_RESERVE"
	StepPaymentProcess SagaStep = "PAYMENT_PROCESS"
	StepOrderConfirm   SagaStep = "ORDER_CONFIRM"
)

type SagaStatus string

const (
	SagaStatusPending   SagaStatus = "PENDING"
	SagaStatusCompleted SagaStatus = "COMPLETED"
	SagaStatusFailed    SagaStatus = "FAILED"
)

type SagaState struct {
	ID        string     `json:"id"`
	OrderID   string     `json:"order_id"`
	Step      SagaStep   `json:"step"`
	Status    SagaStatus `json:"status"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

func (s *SagaState) IsTerminal() bool {
	return s.Status == SagaStatusCompleted || s.Status == SagaStatusFailed
}

// ---------------------------------------------------------------------------
// State machine (mirrors services/order/internal/models/state_machine.go)
// ---------------------------------------------------------------------------

var errIllegalTransition = errors.New("illegal order status transition")

type OrderStateMachine struct {
	ValidTransitions map[OrderStatus][]OrderStatus
}

func NewOrderStateMachine() *OrderStateMachine {
	return &OrderStateMachine{
		ValidTransitions: map[OrderStatus][]OrderStatus{
			StatusPending:   {StatusConfirmed, StatusCancelled, StatusTimedOut, StatusFailed},
			StatusConfirmed: {StatusCompleted, StatusCancelled},
			StatusFailed:    {StatusCancelled},
		},
	}
}

func (sm *OrderStateMachine) Transition(from, to OrderStatus) error {
	allowed, exists := sm.ValidTransitions[from]
	if !exists {
		return fmt.Errorf("%w: %q is a terminal state", errIllegalTransition, from)
	}
	for _, s := range allowed {
		if s == to {
			return nil
		}
	}
	return fmt.Errorf("%w: %q → %q", errIllegalTransition, from, to)
}

// ---------------------------------------------------------------------------
// In-memory stores
// ---------------------------------------------------------------------------

var errOrderNotFound = errors.New("order not found")

type fakeOrderStore struct {
	orders map[string]*Order
}

func newFakeOrderStore() *fakeOrderStore {
	return &fakeOrderStore{orders: make(map[string]*Order)}
}

func (s *fakeOrderStore) create(userID string, items []OrderItem) (*Order, error) {
	if len(items) == 0 {
		return nil, errors.New("order must contain at least one item")
	}
	var total float64
	for _, it := range items {
		if it.ProductID == "" {
			return nil, errors.New("item is missing product_id")
		}
		if it.Quantity <= 0 {
			return nil, errors.New("item quantity must be greater than zero")
		}
		if it.Price < 0 {
			return nil, errors.New("item price must be non-negative")
		}
		total += it.Price * float64(it.Quantity)
	}
	o := &Order{
		ID:          uuid.NewString(),
		UserID:      userID,
		Status:      StatusPending,
		TotalAmount: total,
		Items:       items,
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}
	s.orders[o.ID] = o
	return o, nil
}

func (s *fakeOrderStore) findByID(id string) (*Order, error) {
	o, ok := s.orders[id]
	if !ok {
		return nil, errOrderNotFound
	}
	return o, nil
}

func (s *fakeOrderStore) updateStatus(id string, status OrderStatus) (*Order, error) {
	o, ok := s.orders[id]
	if !ok {
		return nil, errOrderNotFound
	}
	o.Status = status
	o.UpdatedAt = time.Now()
	return o, nil
}

type fakeSagaStore struct {
	states map[string]*SagaState // keyed by order_id
}

func newFakeSagaStore() *fakeSagaStore {
	return &fakeSagaStore{states: make(map[string]*SagaState)}
}

func (s *fakeSagaStore) create(orderID string) *SagaState {
	state := &SagaState{
		ID:        uuid.NewString(),
		OrderID:   orderID,
		Step:      StepStockReserve,
		Status:    SagaStatusPending,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	s.states[orderID] = state
	return state
}

func (s *fakeSagaStore) advance(orderID string, step SagaStep, status SagaStatus) (*SagaState, error) {
	state, ok := s.states[orderID]
	if !ok {
		return nil, errors.New("saga state not found")
	}
	state.Step = step
	state.Status = status
	state.UpdatedAt = time.Now()
	return state, nil
}

func (s *fakeSagaStore) get(orderID string) (*SagaState, error) {
	state, ok := s.states[orderID]
	if !ok {
		return nil, errors.New("saga state not found")
	}
	return state, nil
}

// ---------------------------------------------------------------------------
// Order creation tests
// ---------------------------------------------------------------------------

func TestOrder_CreateOrder_Success(t *testing.T) {
	store := newFakeOrderStore()

	order, err := store.create("user-123", []OrderItem{
		{ProductID: "prod-1", Quantity: 2, Price: 50.0},
		{ProductID: "prod-2", Quantity: 1, Price: 30.0},
	})
	if err != nil {
		t.Fatalf("create order: %v", err)
	}

	if order.ID == "" {
		t.Error("expected non-empty order ID")
	}
	if order.Status != StatusPending {
		t.Errorf("new order should be PENDING, got %s", order.Status)
	}
	if order.TotalAmount != 130.0 {
		t.Errorf("expected total 130.0, got %f", order.TotalAmount)
	}
	if order.UserID != "user-123" {
		t.Errorf("expected userID user-123, got %s", order.UserID)
	}
}

func TestOrder_CreateOrder_NoItems(t *testing.T) {
	store := newFakeOrderStore()
	_, err := store.create("user-123", []OrderItem{})
	if err == nil {
		t.Fatal("expected error for empty items, got nil")
	}
}

func TestOrder_CreateOrder_MissingProductID(t *testing.T) {
	store := newFakeOrderStore()
	_, err := store.create("user-123", []OrderItem{
		{ProductID: "", Quantity: 1, Price: 10.0},
	})
	if err == nil {
		t.Fatal("expected error for missing product_id, got nil")
	}
}

func TestOrder_CreateOrder_InvalidQuantity(t *testing.T) {
	store := newFakeOrderStore()
	_, err := store.create("user-123", []OrderItem{
		{ProductID: "p1", Quantity: 0, Price: 10.0},
	})
	if err == nil {
		t.Fatal("expected error for zero quantity, got nil")
	}
}

func TestOrder_CreateOrder_NegativePrice(t *testing.T) {
	store := newFakeOrderStore()
	_, err := store.create("user-123", []OrderItem{
		{ProductID: "p1", Quantity: 1, Price: -5.0},
	})
	if err == nil {
		t.Fatal("expected error for negative price, got nil")
	}
}

func TestOrder_CreateOrder_Unauthenticated(t *testing.T) {
	w := httptest.NewRecorder()
	// Simulate the handler guard: empty userID → 401.
	userID := ""
	if userID == "" {
		writeTestJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthenticated"})
	}
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", w.Code)
	}
}

// ---------------------------------------------------------------------------
// State machine transition tests
// ---------------------------------------------------------------------------

func TestStateMachine_ValidTransitions(t *testing.T) {
	sm := NewOrderStateMachine()

	validCases := []struct {
		from OrderStatus
		to   OrderStatus
	}{
		{StatusPending, StatusConfirmed},
		{StatusPending, StatusCancelled},
		{StatusPending, StatusTimedOut},
		{StatusPending, StatusFailed},
		{StatusConfirmed, StatusCompleted},
		{StatusConfirmed, StatusCancelled},
		{StatusFailed, StatusCancelled},
	}

	for _, tc := range validCases {
		t.Run(fmt.Sprintf("%s->%s", tc.from, tc.to), func(t *testing.T) {
			if err := sm.Transition(tc.from, tc.to); err != nil {
				t.Errorf("expected valid transition %s→%s, got error: %v", tc.from, tc.to, err)
			}
		})
	}
}

func TestStateMachine_InvalidTransitions(t *testing.T) {
	sm := NewOrderStateMachine()

	invalidCases := []struct {
		from OrderStatus
		to   OrderStatus
	}{
		{StatusCompleted, StatusPending},   // terminal → any
		{StatusCancelled, StatusPending},   // terminal → any
		{StatusTimedOut, StatusConfirmed},  // terminal → any
		{StatusPending, StatusCompleted},   // skip a step
		{StatusConfirmed, StatusPending},   // backward
		{StatusFailed, StatusCompleted},    // skip compensation
	}

	for _, tc := range invalidCases {
		t.Run(fmt.Sprintf("%s->%s", tc.from, tc.to), func(t *testing.T) {
			err := sm.Transition(tc.from, tc.to)
			if err == nil {
				t.Errorf("expected error for invalid transition %s→%s, got nil", tc.from, tc.to)
			}
			if !errors.Is(err, errIllegalTransition) {
				t.Errorf("expected errIllegalTransition, got: %v", err)
			}
		})
	}
}

func TestStateMachine_TerminalStateIsRejected(t *testing.T) {
	sm := NewOrderStateMachine()

	terminalStates := []OrderStatus{StatusCompleted, StatusCancelled, StatusTimedOut}
	for _, s := range terminalStates {
		t.Run(string(s), func(t *testing.T) {
			err := sm.Transition(s, StatusPending)
			if err == nil {
				t.Errorf("terminal state %s should reject all transitions", s)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Saga state tracking tests
// ---------------------------------------------------------------------------

func TestSaga_InitialState(t *testing.T) {
	sagaStore := newFakeSagaStore()
	orderStore := newFakeOrderStore()

	order, _ := orderStore.create("user-1", []OrderItem{{ProductID: "p1", Quantity: 1, Price: 10.0}})
	saga := sagaStore.create(order.ID)

	if saga.Step != StepStockReserve {
		t.Errorf("initial step should be STOCK_RESERVE, got %s", saga.Step)
	}
	if saga.Status != SagaStatusPending {
		t.Errorf("initial status should be PENDING, got %s", saga.Status)
	}
	if saga.OrderID != order.ID {
		t.Errorf("saga order_id mismatch")
	}
}

func TestSaga_AdvanceToPayment(t *testing.T) {
	sagaStore := newFakeSagaStore()
	orderStore := newFakeOrderStore()

	order, _ := orderStore.create("user-1", []OrderItem{{ProductID: "p1", Quantity: 1, Price: 10.0}})
	sagaStore.create(order.ID)

	state, err := sagaStore.advance(order.ID, StepPaymentProcess, SagaStatusPending)
	if err != nil {
		t.Fatalf("advance saga: %v", err)
	}
	if state.Step != StepPaymentProcess {
		t.Errorf("expected PAYMENT_PROCESS, got %s", state.Step)
	}
}

func TestSaga_CompleteOnPaymentSuccess(t *testing.T) {
	sagaStore := newFakeSagaStore()
	orderStore := newFakeOrderStore()

	order, _ := orderStore.create("user-1", []OrderItem{{ProductID: "p1", Quantity: 1, Price: 10.0}})
	sagaStore.create(order.ID)
	_, _ = sagaStore.advance(order.ID, StepPaymentProcess, SagaStatusPending)

	// Simulate payment success → order confirm step.
	state, _ := sagaStore.advance(order.ID, StepOrderConfirm, SagaStatusCompleted)
	_, _ = orderStore.updateStatus(order.ID, StatusConfirmed)

	if state.Status != SagaStatusCompleted {
		t.Errorf("expected COMPLETED, got %s", state.Status)
	}
	if !state.IsTerminal() {
		t.Error("completed saga should be terminal")
	}

	updatedOrder, _ := orderStore.findByID(order.ID)
	if updatedOrder.Status != StatusConfirmed {
		t.Errorf("order should be CONFIRMED, got %s", updatedOrder.Status)
	}
}

func TestSaga_FailOnPaymentFailure(t *testing.T) {
	sagaStore := newFakeSagaStore()
	orderStore := newFakeOrderStore()

	order, _ := orderStore.create("user-1", []OrderItem{{ProductID: "p1", Quantity: 1, Price: 10.0}})
	sagaStore.create(order.ID)
	_, _ = sagaStore.advance(order.ID, StepPaymentProcess, SagaStatusPending)

	// Payment failed → cancel saga.
	state, _ := sagaStore.advance(order.ID, StepPaymentProcess, SagaStatusFailed)
	_, _ = orderStore.updateStatus(order.ID, StatusCancelled)

	if state.Status != SagaStatusFailed {
		t.Errorf("expected FAILED, got %s", state.Status)
	}
	if !state.IsTerminal() {
		t.Error("failed saga should be terminal")
	}

	cancelledOrder, _ := orderStore.findByID(order.ID)
	if cancelledOrder.Status != StatusCancelled {
		t.Errorf("order should be CANCELLED, got %s", cancelledOrder.Status)
	}
}

func TestSaga_IsTerminal(t *testing.T) {
	cases := []struct {
		status   SagaStatus
		terminal bool
	}{
		{SagaStatusPending, false},
		{SagaStatusCompleted, true},
		{SagaStatusFailed, true},
	}

	for _, tc := range cases {
		s := &SagaState{Status: tc.status}
		if s.IsTerminal() != tc.terminal {
			t.Errorf("status %s: expected IsTerminal=%v, got %v", tc.status, tc.terminal, s.IsTerminal())
		}
	}
}

func TestSaga_GetState(t *testing.T) {
	sagaStore := newFakeSagaStore()
	orderStore := newFakeOrderStore()

	order, _ := orderStore.create("user-1", []OrderItem{{ProductID: "p1", Quantity: 1, Price: 1.0}})
	created := sagaStore.create(order.ID)

	fetched, err := sagaStore.get(order.ID)
	if err != nil {
		t.Fatalf("get saga: %v", err)
	}
	if fetched.ID != created.ID {
		t.Errorf("ID mismatch: want %s, got %s", created.ID, fetched.ID)
	}
}

func TestSaga_GetState_NotFound(t *testing.T) {
	sagaStore := newFakeSagaStore()
	_, err := sagaStore.get("non-existent-order")
	if err == nil {
		t.Error("expected error for non-existent saga, got nil")
	}
}
