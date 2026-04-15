// Package psp defines the Payment Service Provider interface and ships a
// SimulatedPSP implementation used for local development and testing.
// Swap SimulatedPSP for a real Stripe/PayPal adapter by implementing PSP.
package psp

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// ChargeRequest carries the data a PSP needs to attempt a charge.
type ChargeRequest struct {
	// PaymentID is the internal payment record identifier.
	PaymentID string
	// OrderID correlates the charge back to an order.
	OrderID string
	// Amount is the charge amount in the smallest currency unit (e.g. cents).
	Amount float64
	// Currency is the ISO 4217 currency code (e.g. "USD").
	Currency string
	// PaymentMethod is an opaque token that the PSP uses to identify the
	// payment instrument (card token, bank account reference, etc.).
	PaymentMethod string
}

// ChargeResult is returned by a successful PSP Charge call.
type ChargeResult struct {
	// TransactionID is the unique identifier assigned by the PSP.
	TransactionID string
	// GatewayRef is an optional secondary reference from the payment gateway.
	GatewayRef string
	// ChargedAt is the timestamp reported by the PSP for the charge.
	ChargedAt time.Time
}

// ChargeError is returned when the PSP declines or cannot process the charge.
type ChargeError struct {
	// Code is a machine-readable decline code (e.g. "insufficient_funds").
	Code string
	// Message is a human-readable description of the failure.
	Message string
}

func (e *ChargeError) Error() string {
	return fmt.Sprintf("psp charge error [%s]: %s", e.Code, e.Message)
}

// PSP is the interface that every payment provider adapter must implement.
// Accepting this interface instead of a concrete struct makes it trivial to
// swap the simulated provider for Stripe, PayPal, or any other gateway.
type PSP interface {
	// Charge attempts to collect payment for the given request.
	// On success it returns a ChargeResult and a nil error.
	// On PSP-level decline it returns nil result and a *ChargeError.
	// On transient infrastructure failure it returns a wrapped non-ChargeError.
	Charge(ctx context.Context, req ChargeRequest) (*ChargeResult, error)
}

// SimulatedPSP is a deterministic stub that produces an 80 % success rate.
// It introduces a 1-3 second synthetic delay to model gateway latency.
// It is safe for concurrent use.
type SimulatedPSP struct{}

// NewSimulatedPSP returns a SimulatedPSP ready for use.
func NewSimulatedPSP() *SimulatedPSP { return &SimulatedPSP{} }

// Charge simulates an 80/20 success/failure distribution.
// The discriminator is the low-order bit of the current nanosecond timestamp
// which provides cheap pseudo-randomness without importing math/rand.
func (s *SimulatedPSP) Charge(ctx context.Context, req ChargeRequest) (*ChargeResult, error) {
	// Simulate gateway latency: 1-3 seconds.
	delay := time.Duration(1+time.Now().UnixNano()%3) * time.Second

	select {
	case <-ctx.Done():
		return nil, fmt.Errorf("psp.SimulatedPSP.Charge: context cancelled during delay: %w", ctx.Err())
	case <-time.After(delay):
	}

	// 80 % success: low-order digit of current nanoseconds is in [0,7].
	if time.Now().UnixNano()%10 < 8 {
		return &ChargeResult{
			TransactionID: uuid.NewString(),
			GatewayRef:    "sim-" + uuid.NewString()[:8],
			ChargedAt:     time.Now().UTC(),
		}, nil
	}

	return nil, &ChargeError{
		Code:    "simulated_decline",
		Message: "simulated gateway decline",
	}
}
