package events

import (
	"time"

	"github.com/google/uuid"
)

// Event is the envelope wrapping every domain event published to the broker.
type Event struct {
	ID            string    `json:"id"`
	Type          string    `json:"type"`
	CorrelationID string    `json:"correlation_id"`
	Timestamp     time.Time `json:"timestamp"`
	Version       int       `json:"version"`
	Payload       any       `json:"payload"`
}

// Event type constants — routing keys used on the RabbitMQ topic exchange.
const (
	OrderCreated      = "order.created"
	OrderConfirmed    = "order.confirmed"
	OrderCancelled    = "order.cancelled"
	OrderCompleted    = "order.completed"
	OrderTimedOut     = "order.timed_out"
	StockReserved     = "product.stock_reserved"
	StockInsufficient = "product.stock_insufficient"
	StockReleased     = "product.stock_released"
	PaymentCompleted  = "payment.completed"
	PaymentFailed     = "payment.failed"
	NotificationSent  = "notification.sent"
)

// ---- Payload types --------------------------------------------------------

// OrderCreatedPayload is published when a new order is placed by the order
// service. Product service consumes this to attempt stock reservation.
type OrderCreatedPayload struct {
	OrderID     string      `json:"order_id"`
	UserID      string      `json:"user_id"`
	Items       []OrderItem `json:"items"`
	TotalAmount float64     `json:"total_amount"`
}

// OrderItem represents a single line item inside an order payload.
type OrderItem struct {
	ProductID string  `json:"product_id"`
	Quantity  int     `json:"quantity"`
	Price     float64 `json:"price"`
}

// StockReservedPayload is published by the product service when stock has been
// successfully reserved for an order.
type StockReservedPayload struct {
	OrderID    string    `json:"order_id"`
	ReservedAt time.Time `json:"reserved_at"`
}

// StockInsufficientPayload is published by the product service when there is
// not enough stock to satisfy an order.
type StockInsufficientPayload struct {
	OrderID   string `json:"order_id"`
	ProductID string `json:"product_id"`
	Requested int    `json:"requested"`
	Available int    `json:"available"`
}

// StockReleasedPayload is published when previously reserved stock is
// returned to the available pool (e.g. after a payment failure).
type StockReleasedPayload struct {
	OrderID    string    `json:"order_id"`
	ReleasedAt time.Time `json:"released_at"`
}

// PaymentCompletedPayload is published by the payment service on success.
type PaymentCompletedPayload struct {
	OrderID       string  `json:"order_id"`
	PaymentID     string  `json:"payment_id"`
	Amount        float64 `json:"amount"`
	TransactionID string  `json:"transaction_id"`
}

// PaymentFailedPayload is published by the payment service on failure.
type PaymentFailedPayload struct {
	OrderID   string `json:"order_id"`
	PaymentID string `json:"payment_id"`
	Reason    string `json:"reason"`
}

// OrderConfirmedPayload is published by the order service after stock + payment
// are both successful.
type OrderConfirmedPayload struct {
	OrderID     string    `json:"order_id"`
	UserID      string    `json:"user_id"`
	ConfirmedAt time.Time `json:"confirmed_at"`
}

// OrderCancelledPayload is published when a saga step fails and the order must
// be rolled back.
type OrderCancelledPayload struct {
	OrderID     string    `json:"order_id"`
	Reason      string    `json:"reason"`
	CancelledAt time.Time `json:"cancelled_at"`
}

// NotificationSentPayload is an acknowledgement from the notification service.
type NotificationSentPayload struct {
	OrderID   string `json:"order_id"`
	UserID    string `json:"user_id"`
	Channel   string `json:"channel"` // "email" | "push"
	MessageID string `json:"message_id"`
}

// ---- Constructor ----------------------------------------------------------

// NewEvent creates an Event envelope with a fresh UUID and current timestamp.
func NewEvent(eventType, correlationID string, payload any) Event {
	return Event{
		ID:            uuid.NewString(),
		Type:          eventType,
		CorrelationID: correlationID,
		Timestamp:     time.Now().UTC(),
		Version:       1,
		Payload:       payload,
	}
}
