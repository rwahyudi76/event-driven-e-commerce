package models_test

import (
	"errors"
	"testing"

	"gitlab.com/w11ga/event-driven-ecommerce/order/internal/models"
)

// ---------------------------------------------------------------------------
// Helper
// ---------------------------------------------------------------------------

// assertTransitionAllowed verifies that the transition succeeds.
func assertTransitionAllowed(t *testing.T, sm *models.OrderStateMachine, from, to models.OrderStatus) {
	t.Helper()
	if err := sm.Transition(from, to); err != nil {
		t.Errorf("expected transition %s → %s to be allowed, got error: %v", from, to, err)
	}
}

// assertTransitionRejected verifies that the transition returns ErrIllegalTransition.
func assertTransitionRejected(t *testing.T, sm *models.OrderStateMachine, from, to models.OrderStatus) {
	t.Helper()
	err := sm.Transition(from, to)
	if err == nil {
		t.Errorf("expected transition %s → %s to be rejected, but got nil error", from, to)
		return
	}
	if !errors.Is(err, models.ErrIllegalTransition) {
		t.Errorf("expected ErrIllegalTransition, got: %v", err)
	}
}

// ---------------------------------------------------------------------------
// Allowed transitions from PENDING
// ---------------------------------------------------------------------------

func TestTransition_PendingToConfirmed(t *testing.T) {
	sm := models.NewOrderStateMachine()
	assertTransitionAllowed(t, sm, models.StatusPending, models.StatusConfirmed)
}

func TestTransition_PendingToFailed(t *testing.T) {
	sm := models.NewOrderStateMachine()
	assertTransitionAllowed(t, sm, models.StatusPending, models.StatusFailed)
}

func TestTransition_PendingToCancelled(t *testing.T) {
	sm := models.NewOrderStateMachine()
	assertTransitionAllowed(t, sm, models.StatusPending, models.StatusCancelled)
}

func TestTransition_PendingToTimedOut(t *testing.T) {
	sm := models.NewOrderStateMachine()
	assertTransitionAllowed(t, sm, models.StatusPending, models.StatusTimedOut)
}

func TestTransition_ConfirmedToCompleted(t *testing.T) {
	sm := models.NewOrderStateMachine()
	assertTransitionAllowed(t, sm, models.StatusConfirmed, models.StatusCompleted)
}

func TestTransition_ConfirmedToCancelled(t *testing.T) {
	sm := models.NewOrderStateMachine()
	assertTransitionAllowed(t, sm, models.StatusConfirmed, models.StatusCancelled)
}

func TestTransition_FailedToCancelled(t *testing.T) {
	sm := models.NewOrderStateMachine()
	assertTransitionAllowed(t, sm, models.StatusFailed, models.StatusCancelled)
}

// ---------------------------------------------------------------------------
// Terminal states: any further transition must be rejected
// ---------------------------------------------------------------------------

func TestTransition_FailedToAnything_Rejected(t *testing.T) {
	sm := models.NewOrderStateMachine()
	// FAILED may only go to CANCELLED; everything else is illegal.
	assertTransitionRejected(t, sm, models.StatusFailed, models.StatusConfirmed)
	assertTransitionRejected(t, sm, models.StatusFailed, models.StatusCompleted)
	assertTransitionRejected(t, sm, models.StatusFailed, models.StatusPending)
	assertTransitionRejected(t, sm, models.StatusFailed, models.StatusTimedOut)
}

func TestTransition_CompletedToAnything_Rejected(t *testing.T) {
	sm := models.NewOrderStateMachine()
	for _, target := range []models.OrderStatus{
		models.StatusPending, models.StatusConfirmed, models.StatusFailed,
		models.StatusCancelled, models.StatusTimedOut,
	} {
		assertTransitionRejected(t, sm, models.StatusCompleted, target)
	}
}

func TestTransition_CancelledToAnything_Rejected(t *testing.T) {
	sm := models.NewOrderStateMachine()
	for _, target := range []models.OrderStatus{
		models.StatusPending, models.StatusConfirmed, models.StatusFailed,
		models.StatusCompleted, models.StatusTimedOut,
	} {
		assertTransitionRejected(t, sm, models.StatusCancelled, target)
	}
}

func TestTransition_TimedOutToAnything_Rejected(t *testing.T) {
	sm := models.NewOrderStateMachine()
	for _, target := range []models.OrderStatus{
		models.StatusPending, models.StatusConfirmed, models.StatusFailed,
		models.StatusCompleted, models.StatusCancelled,
	} {
		assertTransitionRejected(t, sm, models.StatusTimedOut, target)
	}
}

// ---------------------------------------------------------------------------
// Unknown / garbage status
// ---------------------------------------------------------------------------

func TestTransition_UnknownStatus(t *testing.T) {
	// Arrange
	sm := models.NewOrderStateMachine()
	unknown := models.OrderStatus("UNKNOWN_STATUS")

	// Act — transition FROM an unknown status must be rejected.
	err := sm.Transition(unknown, models.StatusCancelled)

	// Assert
	if err == nil {
		t.Error("expected error for transition from unknown status, got nil")
	}
	if !errors.Is(err, models.ErrIllegalTransition) {
		t.Errorf("expected ErrIllegalTransition, got: %v", err)
	}
}

// ---------------------------------------------------------------------------
// MustTransition panics on illegal transitions
// ---------------------------------------------------------------------------

func TestMustTransition_PanicsOnIllegalTransition(t *testing.T) {
	sm := models.NewOrderStateMachine()

	defer func() {
		if r := recover(); r == nil {
			t.Error("expected MustTransition to panic for illegal transition")
		}
	}()

	// COMPLETED is a terminal state — any transition from it must panic.
	sm.MustTransition(models.StatusCompleted, models.StatusPending)
}

func TestMustTransition_DoesNotPanicOnValidTransition(t *testing.T) {
	sm := models.NewOrderStateMachine()

	defer func() {
		if r := recover(); r != nil {
			t.Errorf("MustTransition panicked on valid transition: %v", r)
		}
	}()

	sm.MustTransition(models.StatusPending, models.StatusConfirmed)
}
