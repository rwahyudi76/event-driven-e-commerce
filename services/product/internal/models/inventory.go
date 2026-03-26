package models

import "time"

// Reason constants define the allowed values for InventoryLog.Reason.
const (
	ReasonSale       = "sale"
	ReasonRestock    = "restock"
	ReasonReserve    = "reserve"
	ReasonRelease    = "release"
	ReasonAdjustment = "adjustment"
)

// InventoryLog records every mutation to a product's stock level.
// It provides an auditable history for reconciliation and debugging.
type InventoryLog struct {
	ID        string    `json:"id"`
	ProductID string    `json:"product_id"`
	Change    int       `json:"change"`    // positive = added stock, negative = deducted
	Reason    string    `json:"reason"`    // one of the Reason constants above
	OrderID   string    `json:"order_id"`  // empty string when not order-driven
	CreatedAt time.Time `json:"created_at"`
}

// StockReservation is a transient struct used inside the stock consumer
// to carry per-product reservation data during batch processing.
type StockReservation struct {
	ProductID string
	Quantity  int
	OrderID   string
}
