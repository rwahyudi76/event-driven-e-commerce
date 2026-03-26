package webhooks

import (
	"context"
	"fmt"

	"go.uber.org/zap"

	"gitlab.com/w11ga/event-driven-ecommerce/shared/broker"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/events"
)

// terminalEvents are the domain events whose completion is meaningful enough
// to fan-out to tenant webhooks.
var terminalEvents = []struct {
	queue      string
	routingKey string
}{
	{queue: "webhook.order.confirmed", routingKey: events.OrderConfirmed},
	{queue: "webhook.order.cancelled", routingKey: events.OrderCancelled},
	{queue: "webhook.payment.completed", routingKey: events.PaymentCompleted},
	{queue: "webhook.payment.failed", routingKey: events.PaymentFailed},
}

// Consumer subscribes to all terminal domain events and dispatches each one
// to every registered webhook that has subscribed to that event type.
type Consumer struct {
	mq         *broker.Client
	dispatcher *Dispatcher
	logger     *zap.Logger
}

// NewConsumer constructs a Consumer.
func NewConsumer(mq *broker.Client, dispatcher *Dispatcher, logger *zap.Logger) *Consumer {
	return &Consumer{
		mq:         mq,
		dispatcher: dispatcher,
		logger:     logger,
	}
}

// RegisterConsumers subscribes to all terminal events.
// This must be called once at service startup before the HTTP server starts.
func (c *Consumer) RegisterConsumers() error {
	for _, binding := range terminalEvents {
		binding := binding // capture
		handler := func(ctx context.Context, event events.Event) error {
			return c.handleEvent(ctx, event)
		}
		if err := c.mq.Consume(binding.queue, binding.routingKey, handler); err != nil {
			return fmt.Errorf("webhook consumer: register %q: %w", binding.queue, err)
		}
		c.logger.Info("webhook consumer registered",
			zap.String("queue", binding.queue),
			zap.String("routing_key", binding.routingKey),
		)
	}
	return nil
}

// handleEvent is the per-message handler. It calls DispatchToAll which fans
// the event out to every matching active webhook asynchronously.
// Returning nil acks the RabbitMQ message; an error causes requeue.
func (c *Consumer) handleEvent(ctx context.Context, event events.Event) error {
	c.logger.Debug("webhook consumer received event",
		zap.String("event_type", event.Type),
		zap.String("event_id", event.ID),
		zap.String("correlation_id", event.CorrelationID),
	)

	// DispatchToAll is fire-and-forget per webhook (each delivery runs in its
	// own goroutine) so we ack the broker message immediately. If we waited for
	// all webhook deliveries before acking, a slow recipient would block the
	// consumer queue.
	c.dispatcher.DispatchToAll(ctx, event)
	return nil
}
