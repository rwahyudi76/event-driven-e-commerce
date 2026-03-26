package consumers

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"go.uber.org/zap"

	"gitlab.com/w11ga/event-driven-ecommerce/fraud/internal"
	sharedevents "gitlab.com/w11ga/event-driven-ecommerce/shared/events"
)

const (
	exchange      = "ecommerce.events"
	queueName     = "fraud.order.created"
	routingKey    = sharedevents.OrderCreated
	fraudFlagged  = "fraud.flagged"
	fraudCleared  = "fraud.cleared"
)

// FraudConsumer listens for order.created events, runs fraud detection, and
// publishes fraud.flagged or fraud.cleared back to the exchange.
type FraudConsumer struct {
	conn     *amqp.Connection
	detector *internal.Detector
	log      *zap.Logger
}

// NewFraudConsumer constructs a FraudConsumer.
func NewFraudConsumer(conn *amqp.Connection, detector *internal.Detector, log *zap.Logger) *FraudConsumer {
	return &FraudConsumer{conn: conn, detector: detector, log: log}
}

// Start begins consuming order.created messages. Blocks until ctx is cancelled.
func (c *FraudConsumer) Start(ctx context.Context) error {
	ch, err := c.conn.Channel()
	if err != nil {
		return fmt.Errorf("fraud consumer: open channel: %w", err)
	}
	defer ch.Close()

	// Declare the topic exchange (idempotent).
	if err := ch.ExchangeDeclare(exchange, "topic", true, false, false, false, nil); err != nil {
		return fmt.Errorf("fraud consumer: declare exchange: %w", err)
	}

	q, err := ch.QueueDeclare(queueName, true, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("fraud consumer: declare queue: %w", err)
	}

	if err := ch.QueueBind(q.Name, routingKey, exchange, false, nil); err != nil {
		return fmt.Errorf("fraud consumer: bind queue: %w", err)
	}

	msgs, err := ch.Consume(q.Name, "", false, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("fraud consumer: consume: %w", err)
	}

	c.log.Info("fraud consumer: listening", zap.String("queue", queueName))

	for {
		select {
		case <-ctx.Done():
			return nil
		case msg, ok := <-msgs:
			if !ok {
				return fmt.Errorf("fraud consumer: channel closed")
			}
			if err := c.handle(ctx, ch, msg); err != nil {
				c.log.Error("fraud consumer: handle error", zap.Error(err))
				msg.Nack(false, true) //nolint:errcheck
			} else {
				msg.Ack(false) //nolint:errcheck
			}
		}
	}
}

func (c *FraudConsumer) handle(ctx context.Context, ch *amqp.Channel, msg amqp.Delivery) error {
	var event sharedevents.Event
	if err := json.Unmarshal(msg.Body, &event); err != nil {
		return fmt.Errorf("fraud: unmarshal event: %w", err)
	}

	// Recast the any payload into the typed struct.
	b, _ := json.Marshal(event.Payload)
	var p sharedevents.OrderCreatedPayload
	if err := json.Unmarshal(b, &p); err != nil {
		return fmt.Errorf("fraud: unmarshal payload: %w", err)
	}

	order := internal.OrderInput{
		OrderID: p.OrderID,
		UserID:  p.UserID,
		Amount:  p.TotalAmount,
		// ShippingAddress and CardAdded are enriched from event metadata when
		// available; default to empty for base rule coverage.
		CardAdded: time.Time{},
	}

	result, err := c.detector.Evaluate(ctx, order)
	if err != nil {
		return fmt.Errorf("fraud: evaluate: %w", err)
	}

	// Publish outcome event.
	outType := fraudCleared
	if result.Flagged {
		outType = fraudFlagged
	}

	outEvent := sharedevents.NewEvent(outType, event.CorrelationID, map[string]any{
		"order_id": result.OrderID,
		"user_id":  result.UserID,
		"score":    result.Score,
		"flagged":  result.Flagged,
		"flags":    result.Flags,
	})

	outBody, _ := json.Marshal(outEvent)
	return ch.PublishWithContext(ctx, exchange, outType, false, false, amqp.Publishing{
		ContentType:  "application/json",
		DeliveryMode: amqp.Persistent,
		Body:         outBody,
	})
}
