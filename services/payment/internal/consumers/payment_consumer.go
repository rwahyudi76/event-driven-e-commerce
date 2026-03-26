package consumers

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"gitlab.com/w11ga/event-driven-ecommerce/payment/internal/handlers"
	"gitlab.com/w11ga/event-driven-ecommerce/payment/internal/middleware"
	"gitlab.com/w11ga/event-driven-ecommerce/payment/internal/models"
	"gitlab.com/w11ga/event-driven-ecommerce/payment/internal/repository"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/broker"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/events"
)

// PaymentConsumer subscribes to stock_reserved events and auto-initiates payment.
type PaymentConsumer struct {
	payments    *repository.PaymentRepo
	mq          *broker.Client
	idempotency *middleware.IdempotencyMiddleware
	logger      *zap.Logger
}

// NewPaymentConsumer constructs a PaymentConsumer.
func NewPaymentConsumer(
	payments *repository.PaymentRepo,
	mq *broker.Client,
	idempotency *middleware.IdempotencyMiddleware,
	logger *zap.Logger,
) *PaymentConsumer {
	return &PaymentConsumer{
		payments:    payments,
		mq:          mq,
		idempotency: idempotency,
		logger:      logger,
	}
}

// RegisterAll registers the payment service's event subscriptions.
// Currently consumes: product.stock_reserved
func (c *PaymentConsumer) RegisterAll() error {
	if err := c.mq.Consume(
		"payment.order.stock.reserved",
		events.StockReserved,
		c.handleStockReserved,
	); err != nil {
		return fmt.Errorf("payment_consumer.RegisterAll [stock_reserved]: %w", err)
	}
	c.logger.Info("payment consumer registered", zap.String("queue", "payment.order.stock.reserved"))
	return nil
}

// handleStockReserved reacts to a product.stock_reserved event.
// It enforces idempotency via Redis, creates a PENDING payment row, then
// runs the 80/20 simulation which publishes payment.completed or payment.failed.
func (c *PaymentConsumer) handleStockReserved(e events.Event) error {
	var p events.StockReservedPayload
	if err := remarshal(e.Payload, &p); err != nil {
		return fmt.Errorf("payment_consumer.handleStockReserved: decode payload: %w", err)
	}

	ctx := context.Background()

	// Redis idempotency check: skip if we already processed this order.
	alreadyProcessed, err := c.idempotency.Check(ctx, p.OrderID)
	if err != nil {
		c.logger.Warn("payment_consumer: idempotency check failed, proceeding",
			zap.String("order_id", p.OrderID), zap.Error(err))
	}
	if alreadyProcessed {
		c.logger.Info("payment_consumer: duplicate stock_reserved event, skipping",
			zap.String("order_id", p.OrderID),
		)
		return nil
	}

	// DB-level guard: check if a payment row already exists.
	exists, err := c.payments.ExistsForOrder(ctx, p.OrderID)
	if err != nil {
		return fmt.Errorf("payment_consumer: db existence check: %w", err)
	}
	if exists {
		c.logger.Info("payment_consumer: payment already exists for order, skipping",
			zap.String("order_id", p.OrderID))
		return nil
	}

	// Mark as processing in Redis BEFORE creating the payment row so concurrent
	// deliveries are filtered even if the DB insert is slow.
	if err := c.idempotency.Set(ctx, p.OrderID); err != nil {
		c.logger.Warn("payment_consumer: could not set idempotency key",
			zap.String("order_id", p.OrderID), zap.Error(err))
	}

	payment := &models.Payment{
		ID:            uuid.NewString(),
		OrderID:       p.OrderID,
		Amount:        0, // Will be resolved from order service in a full implementation;
		// for now the simulation uses whatever amount is stored.
		Status:        models.PaymentStatusPending,
		PaymentMethod: models.PaymentMethodSimulated,
	}

	created, err := c.payments.Create(ctx, payment)
	if err != nil {
		return fmt.Errorf("payment_consumer: create payment: %w", err)
	}

	c.logger.Info("payment_consumer: initiating payment for reserved order",
		zap.String("order_id", p.OrderID),
		zap.String("payment_id", created.ID),
	)

	// SimulateAndPublish runs the 80/20 simulation, updates the payment row,
	// and publishes payment.completed or payment.failed. The 1-3s delay runs
	// in a goroutine so the consumer ack is not blocked.
	go handlers.SimulateAndPublish(created, c.payments, c.mq, c.logger)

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
