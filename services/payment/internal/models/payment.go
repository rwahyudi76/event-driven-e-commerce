package models

import (
	"errors"
	"time"
)

// PaymentStatus represents the lifecycle state of a payment.
type PaymentStatus string

const (
	PaymentStatusPending   PaymentStatus = "PENDING"
	PaymentStatusCompleted PaymentStatus = "COMPLETED"
	PaymentStatusFailed    PaymentStatus = "FAILED"
	PaymentStatusRefunded  PaymentStatus = "REFUNDED"
)

// PaymentMethod identifies the payment instrument used.
type PaymentMethod string

const (
	PaymentMethodCard        PaymentMethod = "CARD"
	PaymentMethodBankTransfer PaymentMethod = "BANK_TRANSFER"
	PaymentMethodWallet      PaymentMethod = "WALLET"
	PaymentMethodSimulated   PaymentMethod = "SIMULATED" // used in non-production flows
)

// Payment is the aggregate root for the payment service. It tracks the full
// lifecycle of a single payment attempt linked to one order.
type Payment struct {
	ID            string        `json:"id"`
	OrderID       string        `json:"order_id"`
	Amount        float64       `json:"amount"`
	Status        PaymentStatus `json:"status"`
	TransactionID string        `json:"transaction_id,omitempty"`
	PaymentMethod PaymentMethod `json:"payment_method"`
	FailureReason string        `json:"failure_reason,omitempty"`
	CreatedAt     time.Time     `json:"created_at"`
	UpdatedAt     time.Time     `json:"updated_at"`
}

// CreatePaymentRequest is the inbound payload for POST /payments (manual trigger).
type CreatePaymentRequest struct {
	OrderID       string        `json:"order_id"`
	Amount        float64       `json:"amount"`
	PaymentMethod PaymentMethod `json:"payment_method"`
}

// Validate checks the request for required fields and sensible values.
func (r *CreatePaymentRequest) Validate() error {
	if r.OrderID == "" {
		return ErrMissingOrderID
	}
	if r.Amount <= 0 {
		return ErrInvalidAmount
	}
	if r.PaymentMethod == "" {
		return ErrMissingPaymentMethod
	}
	return nil
}

// Domain sentinel errors.
var (
	ErrPaymentNotFound     = errors.New("payment not found")
	ErrMissingOrderID      = errors.New("order_id is required")
	ErrInvalidAmount       = errors.New("amount must be greater than zero")
	ErrMissingPaymentMethod = errors.New("payment_method is required")
	ErrDuplicatePayment    = errors.New("payment already exists for this order")
)
