package saga

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"gitlab.com/w11ga/event-driven-ecommerce/order/internal/models"
	"gitlab.com/w11ga/event-driven-ecommerce/order/internal/repository"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/broker"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/events"
)

const sagaTimeout = 5 * time.Minute

// Orchestrator drives the order-creation saga. It reacts to domain events
// emitted by other services and advances (or compensates) the saga accordingly.
//
// Saga steps in the happy path:
//
//	STOCK_RESERVE  → order.created published, product service reserves stock
//	PAYMENT_PROCESS → stock_reserved received, payment service auto-triggers
//	ORDER_CONFIRM  → payment_completed received, order confirmed
type Orchestrator struct {
	orders *repository.OrderRepo
	sagas  *repository.SagaRepo
	mq     *broker.Client
	logger *zap.Logger
}

// NewOrchestrator constructs an Orchestrator.
func NewOrchestrator(
	orders *repository.OrderRepo,
	sagas *repository.SagaRepo,
	mq *broker.Client,
	logger *zap.Logger,
) *Orchestrator {
	return &Orchestrator{orders: orders, sagas: sagas, mq: mq, logger: logger}
}

// OnOrderCreated is called immediately after a new Order row is created.
// It initialises the SagaState at STOCK_RESERVE/PENDING and publishes
// order.created so the product service can attempt stock reservation.
func (o *Orchestrator) OnOrderCreated(ctx context.Context, order *models.Order) error {
	sagaState := &models.SagaState{
		ID:      uuid.NewString(),
		OrderID: order.ID,
		Step:    models.StepStockReserve,
		Status:  models.SagaStatusPending,
	}
	if _, err := o.sagas.CreateSagaState(ctx, sagaState); err != nil {
		return fmt.Errorf("saga.OnOrderCreated: create saga state: %w", err)
	}

	payload := events.OrderCreatedPayload{
		OrderID:     order.ID,
		UserID:      order.UserID,
		TotalAmount: order.TotalAmount,
		Items:       toEventItems(order.Items),
	}
	evt := events.NewEvent(events.OrderCreated, order.ID, payload)
	if err := o.mq.Publish(ctx, evt, events.OrderCreated); err != nil {
		return fmt.Errorf("saga.OnOrderCreated: publish: %w", err)
	}

	o.logger.Info("saga: order created, stock reserve step initiated",
		zap.String("order_id", order.ID),
		zap.String("saga_id", sagaState.ID),
	)
	return nil
}

// OnStockReserved advances the saga from STOCK_RESERVE to PAYMENT_PROCESS.
// The payment service auto-triggers on stock_reserved, so no additional
// publish is needed here — just update the saga step.
func (o *Orchestrator) OnStockReserved(ctx context.Context, payload events.StockReservedPayload) error {
	_, err := o.sagas.UpdateSagaStep(ctx, payload.OrderID, models.StepPaymentProcess, models.SagaStatusPending)
	if err != nil {
		return fmt.Errorf("saga.OnStockReserved: update step: %w", err)
	}

	o.logger.Info("saga: stock reserved, advancing to payment step",
		zap.String("order_id", payload.OrderID),
	)
	return nil
}

// OnPaymentCompleted advances the saga to ORDER_CONFIRM, updates the order
// status to CONFIRMED, and publishes order.confirmed.
func (o *Orchestrator) OnPaymentCompleted(ctx context.Context, payload events.PaymentCompletedPayload) error {
	order, err := o.orders.UpdateStatus(ctx, payload.OrderID, models.StatusConfirmed)
	if err != nil {
		return fmt.Errorf("saga.OnPaymentCompleted: update order status: %w", err)
	}

	if _, err := o.sagas.UpdateSagaStep(ctx, payload.OrderID, models.StepOrderConfirm, models.SagaStatusCompleted); err != nil {
		return fmt.Errorf("saga.OnPaymentCompleted: update saga step: %w", err)
	}

	confirmed := events.OrderConfirmedPayload{
		OrderID:     order.ID,
		UserID:      order.UserID,
		ConfirmedAt: time.Now().UTC(),
	}
	evt := events.NewEvent(events.OrderConfirmed, order.ID, confirmed)
	if err := o.mq.Publish(ctx, evt, events.OrderConfirmed); err != nil {
		return fmt.Errorf("saga.OnPaymentCompleted: publish confirmed: %w", err)
	}

	o.logger.Info("saga: payment completed, order confirmed",
		zap.String("order_id", payload.OrderID),
		zap.String("payment_id", payload.PaymentID),
	)
	return nil
}

// OnPaymentFailed compensates the saga: cancels the order and publishes
// order.cancelled (which triggers stock release by the product service and
// a notification to the user).
func (o *Orchestrator) OnPaymentFailed(ctx context.Context, payload events.PaymentFailedPayload) error {
	return o.cancelOrder(ctx, payload.OrderID,
		fmt.Sprintf("payment failed: %s", payload.Reason))
}

// OnStockInsufficient cancels the order immediately — no stock was reserved so
// no compensation is required beyond the cancellation notification.
func (o *Orchestrator) OnStockInsufficient(ctx context.Context, payload events.StockInsufficientPayload) error {
	return o.cancelOrder(ctx, payload.OrderID,
		fmt.Sprintf("insufficient stock for product %s (requested %d, available %d)",
			payload.ProductID, payload.Requested, payload.Available))
}

// CheckTimeouts scans for sagas stuck in PENDING for longer than sagaTimeout
// and auto-cancels them.  Intended to be called on a regular schedule (e.g.
// every minute via a ticker in main).
func (o *Orchestrator) CheckTimeouts(ctx context.Context) error {
	cutoff := time.Now().UTC().Add(-sagaTimeout)
	stale, err := o.sagas.ListStaleSagas(ctx, cutoff)
	if err != nil {
		return fmt.Errorf("saga.CheckTimeouts: list stale: %w", err)
	}

	for _, s := range stale {
		o.logger.Warn("saga timeout: auto-cancelling order",
			zap.String("order_id", s.OrderID),
			zap.String("step", string(s.Step)),
			zap.Time("updated_at", s.UpdatedAt),
		)
		if err := o.cancelOrder(ctx, s.OrderID, "saga timed out after 5 minutes"); err != nil {
			o.logger.Error("saga.CheckTimeouts: cancel failed",
				zap.String("order_id", s.OrderID), zap.Error(err))
		}
	}
	return nil
}

// cancelOrder is the shared compensation path: update order → CANCELLED,
// update saga → FAILED, publish order.cancelled.
func (o *Orchestrator) cancelOrder(ctx context.Context, orderID, reason string) error {
	if _, err := o.orders.UpdateStatus(ctx, orderID, models.StatusCancelled); err != nil {
		return fmt.Errorf("saga.cancelOrder: update order status: %w", err)
	}

	// Use the current step as-is; just mark the saga failed.
	saga, _ := o.sagas.GetSagaState(ctx, orderID)
	step := models.StepStockReserve
	if saga != nil {
		step = saga.Step
	}
	if _, err := o.sagas.UpdateSagaStep(ctx, orderID, step, models.SagaStatusFailed); err != nil {
		o.logger.Warn("saga.cancelOrder: could not update saga step", zap.Error(err))
	}

	cancelled := events.OrderCancelledPayload{
		OrderID:     orderID,
		Reason:      reason,
		CancelledAt: time.Now().UTC(),
	}
	evt := events.NewEvent(events.OrderCancelled, orderID, cancelled)
	if err := o.mq.Publish(ctx, evt, events.OrderCancelled); err != nil {
		return fmt.Errorf("saga.cancelOrder: publish: %w", err)
	}

	o.logger.Info("saga: order cancelled", zap.String("order_id", orderID), zap.String("reason", reason))
	return nil
}

// toEventItems converts internal order items to the shared event item type.
func toEventItems(items []models.OrderItem) []events.OrderItem {
	out := make([]events.OrderItem, len(items))
	for i, it := range items {
		out[i] = events.OrderItem{
			ProductID: it.ProductID,
			Quantity:  it.Quantity,
			Price:     it.Price,
		}
	}
	return out
}
