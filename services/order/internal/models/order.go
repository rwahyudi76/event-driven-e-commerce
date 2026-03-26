package models

import (
	"time"
)

// OrderStatus represents the lifecycle state of an order.
type OrderStatus string

const (
	StatusPending   OrderStatus = "PENDING"
	StatusConfirmed OrderStatus = "CONFIRMED"
	StatusFailed    OrderStatus = "FAILED"
	StatusCompleted OrderStatus = "COMPLETED"
	StatusCancelled OrderStatus = "CANCELLED"
	StatusTimedOut  OrderStatus = "TIMED_OUT"
)

// OrderItem is a single line item belonging to an order.
type OrderItem struct {
	ProductID string  `json:"product_id"`
	Quantity  int     `json:"quantity"`
	Price     float64 `json:"price"`
}

// Order is the core aggregate root for the order service.
type Order struct {
	ID          string      `json:"id"`
	UserID      string      `json:"user_id"`
	Status      OrderStatus `json:"status"`
	TotalAmount float64     `json:"total_amount"`
	Items       []OrderItem `json:"items"`
	CreatedAt   time.Time   `json:"created_at"`
	UpdatedAt   time.Time   `json:"updated_at"`
}

// CreateOrderRequest is the inbound payload for POST /orders.
type CreateOrderRequest struct {
	Items []OrderItem `json:"items"`
}

// Validate checks that the request contains at least one item with a valid
// quantity and a non-empty product ID.
func (r *CreateOrderRequest) Validate() error {
	if len(r.Items) == 0 {
		return ErrNoItems
	}
	for _, it := range r.Items {
		if it.ProductID == "" {
			return ErrMissingProductID
		}
		if it.Quantity <= 0 {
			return ErrInvalidQuantity
		}
		if it.Price < 0 {
			return ErrNegativePrice
		}
	}
	return nil
}

// TotalFor computes the sum of (price × quantity) across all items.
func TotalFor(items []OrderItem) float64 {
	var total float64
	for _, it := range items {
		total += it.Price * float64(it.Quantity)
	}
	return total
}
