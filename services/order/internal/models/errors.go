package models

import "errors"

// Domain-level sentinel errors used across models, repository, and handlers.
var (
	ErrOrderNotFound    = errors.New("order not found")
	ErrSagaNotFound     = errors.New("saga state not found")
	ErrNoItems          = errors.New("order must contain at least one item")
	ErrMissingProductID = errors.New("item is missing product_id")
	ErrInvalidQuantity  = errors.New("item quantity must be greater than zero")
	ErrNegativePrice    = errors.New("item price must be non-negative")
	ErrIllegalTransition = errors.New("illegal order status transition")
)
