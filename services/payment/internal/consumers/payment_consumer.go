package consumers

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"gitlab.com/w11ga/event-driven-ecommerce/payment/internal/handlers"
	"gitlab.com/w11ga/event-driven-ecommerce/payment/internal/models"
	"gitlab.com/w11ga/event-driven-ecommerce/payment/internal/psp"
	"gitlab.com/w11ga/event-driven-ecommerce/payment/internal/repository"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/broker"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/events"
)

// IdempotencyGuard is the subset of middleware.IdempotencyMiddleware used by
// the consumer. Declared here so tests can substitute a lightweight fake
// without importing Redis.
type IdempotencyGuard interface {
	Check(ctx context.Context, orderID string) (bool, error)
	Set(ctx context.Context, orderID string) error
}

// PaymentConsumer subscribes to stock_reserved events and auto-initiates payment.
type PaymentConsumer struct {
	payments    repository.PaymentRepository
	provider    psp.PSP
	mq          *broker.Client
	idempotency IdempotencyGuard
	logger      *zap.Logger
}

// NewPaymentConsumer constructs a PaymentConsumer.
func NewPaymentConsumer(
	payments repository.PaymentRepository,
	provider psp.PSP,
	mq *broker.Client,
	idempotency IdempotencyGuard,
	logger *zap.Logger,
) *PaymentConsumer {
	return &PaymentConsumer{
		payments:    payments,
		provider:    provider,
		mq:          mq,
		idempotency: idempotency,
		logger:      logger,
	}
}

// RegisterAll registers the payment service's event subscriptions with the
// broker. Currently consumes: product.stock_reserved.
func (c *PaymentConsumer) RegisterAll() error {
	if err := c.mq.Consume(
		"payment.order.stock.reserved",
		events.StockReserved,
		c.handleStockReserved,
	); err != nil {
		return fmt.Errorf("payment_consumer.RegisterAll [stock_reserved]: %w", err)
	}
	c.logger.Info("payment consumer registered",
		zap.String("queue", "payment.order.stock.reserved"),
	)
	return nil
}

// handleStockReserved reacts to a product.stock_reserved event.
//
// Processing steps:
//  1. Decode the StockReservedPayload from the event envelope.
//  2. Check Redis idempotency key — skip if already processed.
//  3. Check DB for an existing payment row — skip if one exists.
//  4. Set the Redis idempotency key before the DB insert to guard concurrent
//     deliveries that race through step 2.
//  5. Insert a PENDING payment row with a fresh UUID transaction_id.
//  6. Ack the AMQP message immediately (return nil) so the broker does not
//     hold the slot while the PSP call is in flight.
//  7. Dispatch ChargeAndPublish in a goroutine — it calls the PSP, updates
//     the payment row, and publishes payment.completed or payment.failed.
//
// The function signature matches broker.Client.Consume's handler type:
// func(ctx context.Context, e events.Event) error.
func (c *PaymentConsumer) handleStockReserved(ctx context.Context, e events.Event) error {
	var p events.StockReservedPayload
	if err := remarshal(e.Payload, &p); err != nil {
		// A decode failure is unrecoverable for this message — return the error
		// so the broker nacks it into the DLQ rather than endlessly requeuing.
		return fmt.Errorf("payment_consumer.handleStockReserved: decode payload: %w", err)
	}

	// --- Step 2: Redis idempotency check ---
	alreadyProcessed, err := c.idempotency.Check(ctx, p.OrderID)
	if err != nil {
		// A Redis failure is transient; log and continue so we do not block
		// processing on an unavailable cache.
		c.logger.Warn("payment_consumer: idempotency check failed, proceeding",
			zap.String("order_id", p.OrderID),
			zap.Error(err),
		)
	}
	if alreadyProcessed {
		c.logger.Info("payment_consumer: duplicate stock_reserved event, skipping",
			zap.String("order_id", p.OrderID),
		)
		return nil
	}

	// --- Step 3: DB-level guard ---
	exists, err := c.payments.ExistsForOrder(ctx, p.OrderID)
	if err != nil {
		return fmt.Errorf("payment_consumer: db existence check: %w", err)
	}
	if exists {
		c.logger.Info("payment_consumer: payment already exists for order, skipping",
			zap.String("order_id", p.OrderID),
		)
		return nil
	}

	// --- Step 4: Claim the slot in Redis before the DB insert ---
	if setErr := c.idempotency.Set(ctx, p.OrderID); setErr != nil {
		// Non-fatal: the DB unique constraint on order_id is the hard guard.
		c.logger.Warn("payment_consumer: could not set idempotency key",
			zap.String("order_id", p.OrderID),
			zap.Error(setErr),
		)
	}

	// --- Step 5: Insert PENDING payment row ---
	// Amount is intentionally 0 here because StockReservedPayload does not
	// carry financial data. The authoritative amount lives in the order
	// service and will be resolved via a query in a future implementation.
	// The PSP simulation does not validate amount so this is safe for Phase 1.
	payment := &models.Payment{
		ID:            uuid.NewString(),
		OrderID:       p.OrderID,
		Amount:        0,
		Status:        models.PaymentStatusPending,
		PaymentMethod: models.PaymentMethodSimulated,
	}

	created, err := c.payments.Create(ctx, payment)
	if err != nil {
		return fmt.Errorf("payment_consumer: create payment: %w", err)
	}

	c.logger.Info("payment_consumer: PENDING payment created, dispatching charge",
		zap.String("order_id", p.OrderID),
		zap.String("payment_id", created.ID),
	)

	// --- Steps 6 & 7: Ack immediately, charge asynchronously ---
	// ChargeAndPublish runs in a detached goroutine so this handler returns nil
	// (causing broker.Consume to ack the delivery) before the PSP call blocks.
	// The goroutine uses a background context because the per-message context
	// from broker.Consume carries a 30-second deadline that would be reached
	// long before the PSP responds.
	go handlers.ChargeAndPublish(
		ctx,
		created,
		c.payments,
		c.provider,
		c.mq,
		c.logger,
	)

	return nil
}

// remarshal round-trips an any payload through JSON to populate a typed struct.
func remarshal(src any, dst any) error {
	b, err := json.Marshal(src)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, dst)
}
