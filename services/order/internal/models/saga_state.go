package models

import "time"

// SagaStep enumerates the ordered steps of the order-creation saga.
type SagaStep string

const (
	StepStockReserve    SagaStep = "STOCK_RESERVE"
	StepPaymentProcess  SagaStep = "PAYMENT_PROCESS"
	StepOrderConfirm    SagaStep = "ORDER_CONFIRM"
)

// SagaStatus represents the current completion state of a saga (or one of its
// steps when used for fine-grained tracking).
type SagaStatus string

const (
	SagaStatusPending   SagaStatus = "PENDING"
	SagaStatusCompleted SagaStatus = "COMPLETED"
	SagaStatusFailed    SagaStatus = "FAILED"
)

// SagaState tracks where an individual order sits inside the distributed saga.
// Each order has exactly one SagaState row; only the current step and status
// are mutated as the saga advances.
type SagaState struct {
	ID        string     `json:"id"`
	OrderID   string     `json:"order_id"`
	Step      SagaStep   `json:"step"`
	Status    SagaStatus `json:"status"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// IsTerminal returns true when the saga has reached a final state and no
// further step transitions should be applied.
func (s *SagaState) IsTerminal() bool {
	return s.Status == SagaStatusCompleted || s.Status == SagaStatusFailed
}

// OrderWithSaga bundles an Order with its saga state for API responses that
// need to expose saga progress to callers (e.g. GET /orders/:id).
type OrderWithSaga struct {
	Order     *Order     `json:"order"`
	SagaState *SagaState `json:"saga_state,omitempty"`
}
