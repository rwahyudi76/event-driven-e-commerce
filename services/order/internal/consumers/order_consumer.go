package consumers

import (
	"context"
	"encoding/json"
	"fmt"

	"go.uber.org/zap"

	"gitlab.com/w11ga/event-driven-ecommerce/order/internal/saga"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/broker"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/events"
)

// OrderConsumer subscribes to events produced by the product and payment
// services and routes them to the saga orchestrator.
type OrderConsumer struct {
	orch   *saga.Orchestrator
	mq     *broker.Client
	logger *zap.Logger
}

// NewOrderConsumer constructs an OrderConsumer.
func NewOrderConsumer(orch *saga.Orchestrator, mq *broker.Client, logger *zap.Logger) *OrderConsumer {
	return &OrderConsumer{orch: orch, mq: mq, logger: logger}
}

// RegisterAll sets up all four subscriptions. Call once during service startup
// after the broker connection is established.
func (c *OrderConsumer) RegisterAll() error {
	bindings := []struct {
		queue      string
		routingKey string
		handler    func(context.Context, events.Event) error
	}{
		{
			queue:      "order.stock.reserved",
			routingKey: events.StockReserved,
			handler:    c.handleStockReserved,
		},
		{
			queue:      "order.stock.insufficient",
			routingKey: events.StockInsufficient,
			handler:    c.handleStockInsufficient,
		},
		{
			queue:      "order.payment.completed",
			routingKey: events.PaymentCompleted,
			handler:    c.handlePaymentCompleted,
		},
		{
			queue:      "order.payment.failed",
			routingKey: events.PaymentFailed,
			handler:    c.handlePaymentFailed,
		},
	}

	for _, b := range bindings {
		if err := c.mq.Consume(b.queue, b.routingKey, b.handler); err != nil {
			return fmt.Errorf("order_consumer.RegisterAll [%s]: %w", b.queue, err)
		}
		c.logger.Info("order consumer registered", zap.String("queue", b.queue))
	}
	return nil
}

// handleStockReserved routes a product.stock_reserved event to the orchestrator.
func (c *OrderConsumer) handleStockReserved(ctx context.Context, e events.Event) error {
	var p events.StockReservedPayload
	if err := remarshal(e.Payload, &p); err != nil {
		return fmt.Errorf("order_consumer.handleStockReserved: decode payload: %w", err)
	}
	c.logger.Info("order consumer: stock reserved",
		zap.String("order_id", p.OrderID),
		zap.String("event_id", e.ID),
	)
	return c.orch.OnStockReserved(ctx, p)
}

// handleStockInsufficient routes a product.stock_insufficient event.
func (c *OrderConsumer) handleStockInsufficient(ctx context.Context, e events.Event) error {
	var p events.StockInsufficientPayload
	if err := remarshal(e.Payload, &p); err != nil {
		return fmt.Errorf("order_consumer.handleStockInsufficient: decode payload: %w", err)
	}
	c.logger.Info("order consumer: stock insufficient",
		zap.String("order_id", p.OrderID),
		zap.String("product_id", p.ProductID),
		zap.Int("requested", p.Requested),
		zap.Int("available", p.Available),
	)
	return c.orch.OnStockInsufficient(ctx, p)
}

// handlePaymentCompleted routes a payment.completed event.
func (c *OrderConsumer) handlePaymentCompleted(ctx context.Context, e events.Event) error {
	var p events.PaymentCompletedPayload
	if err := remarshal(e.Payload, &p); err != nil {
		return fmt.Errorf("order_consumer.handlePaymentCompleted: decode payload: %w", err)
	}
	c.logger.Info("order consumer: payment completed",
		zap.String("order_id", p.OrderID),
		zap.String("payment_id", p.PaymentID),
		zap.Float64("amount", p.Amount),
	)
	return c.orch.OnPaymentCompleted(ctx, p)
}

// handlePaymentFailed routes a payment.failed event.
func (c *OrderConsumer) handlePaymentFailed(ctx context.Context, e events.Event) error {
	var p events.PaymentFailedPayload
	if err := remarshal(e.Payload, &p); err != nil {
		return fmt.Errorf("order_consumer.handlePaymentFailed: decode payload: %w", err)
	}
	c.logger.Info("order consumer: payment failed",
		zap.String("order_id", p.OrderID),
		zap.String("payment_id", p.PaymentID),
		zap.String("reason", p.Reason),
	)
	return c.orch.OnPaymentFailed(ctx, p)
}

// remarshal round-trips an any payload (decoded from JSON as map[string]any)
// through JSON encoding/decoding to populate a typed struct. This is necessary
// because the broker deserialises the Event envelope with Payload as any.
func remarshal(src any, dst any) error {
	b, err := json.Marshal(src)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, dst)
}
