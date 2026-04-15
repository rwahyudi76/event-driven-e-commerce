package repository

import (
	"context"

	"gitlab.com/w11ga/event-driven-ecommerce/payment/internal/models"
)

// PaymentRepository is the persistence contract for the payment domain.
// Consumers and handlers depend on this interface so that fakes can be
// substituted in unit tests without touching the real database.
type PaymentRepository interface {
	// Create inserts a new payment record and returns the persisted Payment.
	Create(ctx context.Context, p *models.Payment) (*models.Payment, error)

	// FindByOrderID retrieves the most-recent payment for the given order.
	// Returns models.ErrPaymentNotFound when no row exists.
	FindByOrderID(ctx context.Context, orderID string) (*models.Payment, error)

	// UpdateStatus sets the payment's status, transaction ID, and failure reason.
	// Returns the updated Payment or models.ErrPaymentNotFound when the ID is
	// unknown.
	UpdateStatus(
		ctx context.Context,
		id string,
		status models.PaymentStatus,
		transactionID, failureReason string,
	) (*models.Payment, error)

	// ExistsForOrder returns true when at least one payment row exists for the
	// given orderID. Used by the idempotency layer.
	ExistsForOrder(ctx context.Context, orderID string) (bool, error)
}
