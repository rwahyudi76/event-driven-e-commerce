package models

import "fmt"

// OrderStateMachine encodes the allowed status transitions for an order.
// Any transition not present in ValidTransitions is illegal.
type OrderStateMachine struct {
	ValidTransitions map[OrderStatus][]OrderStatus
}

// NewOrderStateMachine returns a machine pre-loaded with all legal transitions.
//
// Transition graph:
//
//	PENDING  → CONFIRMED | CANCELLED | TIMED_OUT
//	CONFIRMED → COMPLETED | CANCELLED
//	FAILED   → CANCELLED
//	CANCELLED → (terminal)
//	COMPLETED → (terminal)
//	TIMED_OUT → (terminal)
func NewOrderStateMachine() *OrderStateMachine {
	return &OrderStateMachine{
		ValidTransitions: map[OrderStatus][]OrderStatus{
			StatusPending:   {StatusConfirmed, StatusCancelled, StatusTimedOut, StatusFailed},
			StatusConfirmed: {StatusCompleted, StatusCancelled},
			StatusFailed:    {StatusCancelled},
		},
	}
}

// Transition validates that moving an order from `from` to `to` is legal.
// Returns ErrIllegalTransition when the move is not permitted.
func (sm *OrderStateMachine) Transition(from, to OrderStatus) error {
	allowed, exists := sm.ValidTransitions[from]
	if !exists {
		return fmt.Errorf("%w: %q is a terminal state", ErrIllegalTransition, from)
	}
	for _, s := range allowed {
		if s == to {
			return nil
		}
	}
	return fmt.Errorf("%w: %q → %q", ErrIllegalTransition, from, to)
}

// MustTransition is like Transition but panics on invalid moves.
// Only use in test helpers or guaranteed-safe code paths.
func (sm *OrderStateMachine) MustTransition(from, to OrderStatus) {
	if err := sm.Transition(from, to); err != nil {
		panic(err)
	}
}
