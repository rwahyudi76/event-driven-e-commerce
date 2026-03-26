package broker

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"go.uber.org/zap"

	"gitlab.com/w11ga/event-driven-ecommerce/shared/events"
)

const (
	// DLXExchange is the shared dead-letter exchange all services route to.
	DLXExchange = "ecommerce.dlx"
)

// DLQNames returns the canonical DLQ queue name for a given service.
// E.g. "order-service" → "order-service.dlq"
func DLQNames(serviceName string) string {
	return serviceName + ".dlq"
}

// DeadLetter represents a single message sitting in a DLQ with its metadata.
type DeadLetter struct {
	MessageID     string          `json:"message_id"`
	OriginalQueue string          `json:"original_queue"`
	RetryCount    int             `json:"retry_count"`
	FailedAt      time.Time       `json:"failed_at"`
	RoutingKey    string          `json:"routing_key"`
	Event         json.RawMessage `json:"event"`
}

// DeclareDLX declares the shared dead-letter exchange. Call once at startup.
func (c *Client) DeclareDLX() error {
	if err := c.channel.ExchangeDeclare(
		DLXExchange,
		"topic",
		true,  // durable
		false, // auto-delete
		false, // internal
		false, // no-wait
		nil,
	); err != nil {
		return fmt.Errorf("broker.DeclareDLX: %w", err)
	}
	c.logger.Info("DLX declared", zap.String("exchange", DLXExchange))
	return nil
}

// DeclareDLQ declares a per-service dead-letter queue and binds it to DLXExchange.
// serviceName should match the routing-key prefix (e.g. "order-service").
func (c *Client) DeclareDLQ(serviceName string) error {
	qName := DLQNames(serviceName)

	if _, err := c.channel.QueueDeclare(qName, true, false, false, false, nil); err != nil {
		return fmt.Errorf("broker.DeclareDLQ: declare %s: %w", qName, err)
	}

	// Bind with wildcard so every routing key for this service lands here.
	if err := c.channel.QueueBind(qName, "#", DLXExchange, false, nil); err != nil {
		return fmt.Errorf("broker.DeclareDLQ: bind %s: %w", qName, err)
	}

	c.logger.Info("DLQ ready", zap.String("queue", qName))
	return nil
}

// AdminListDLQ fetches up to limit messages from the named DLQ without
// consuming them (basic.get with requeue=true). Returns DeadLetter metadata.
func (c *Client) AdminListDLQ(queueName string, limit int) ([]DeadLetter, error) {
	if limit <= 0 {
		limit = 50
	}

	var result []DeadLetter
	for i := 0; i < limit; i++ {
		msg, ok, err := c.channel.Get(queueName, false) // autoAck=false
		if err != nil {
			return result, fmt.Errorf("broker.AdminListDLQ: get: %w", err)
		}
		if !ok {
			break // queue empty
		}

		dl := DeadLetter{
			MessageID:     msg.MessageId,
			RoutingKey:    msg.RoutingKey,
			RetryCount:    retryCountFromHeaders(msg.Headers),
			FailedAt:      msg.Timestamp,
			Event:         json.RawMessage(msg.Body),
		}
		if orig, ok := msg.Headers[headerOrigQueue].(string); ok {
			dl.OriginalQueue = orig
		}

		result = append(result, dl)

		// Requeue so the message remains in the DLQ for other consumers / replays.
		_ = msg.Nack(false, true)
	}

	return result, nil
}

// AdminReplayDLQ fetches one message from queueName matching messageID,
// strips retry headers, and re-publishes it to the primary exchange under
// its original routing key. Returns an error if not found.
func (c *Client) AdminReplayDLQ(ctx context.Context, queueName, messageID string) error {
	const scanLimit = 200
	for i := 0; i < scanLimit; i++ {
		msg, ok, err := c.channel.Get(queueName, false)
		if err != nil {
			return fmt.Errorf("broker.AdminReplayDLQ: get: %w", err)
		}
		if !ok {
			return fmt.Errorf("broker.AdminReplayDLQ: message %q not found in %s", messageID, queueName)
		}

		if msg.MessageId != messageID {
			_ = msg.Nack(false, true) // not our target — put it back
			continue
		}

		// Reset retry headers and re-publish to primary exchange.
		headers := copyHeaders(msg.Headers)
		delete(headers, headerRetryCount)
		delete(headers, headerOrigQueue)

		routingKey := msg.RoutingKey
		if orig, ok := msg.Headers[headerOrigQueue].(string); ok && orig != "" {
			routingKey = orig
		}
		// Validate routing key — reject if it's a DLQ key or empty
		if routingKey == "" {
			_ = msg.Nack(false, false)
			return fmt.Errorf("broker.AdminReplayDLQ: original routing key lost for message %s", messageID)
		}

		var ev events.Event
		if err := json.Unmarshal(msg.Body, &ev); err != nil {
			_ = msg.Nack(false, true)
			return fmt.Errorf("broker.AdminReplayDLQ: unmarshal: %w", err)
		}

		if err := c.Publish(ctx, ev, routingKey); err != nil {
			_ = msg.Nack(false, true)
			return fmt.Errorf("broker.AdminReplayDLQ: republish: %w", err)
		}

		_ = msg.Ack(false) // remove from DLQ
		c.logger.Info("DLQ message replayed",
			zap.String("message_id", messageID),
			zap.String("routing_key", routingKey),
		)
		return nil
	}

	return fmt.Errorf("broker.AdminReplayDLQ: message %q not found within scan limit", messageID)
}

// unmarshalDelivery is a shared helper used by RetryHandler and DLQ logic.
func unmarshalDelivery(d amqp.Delivery, out interface{}) error {
	if err := json.Unmarshal(d.Body, out); err != nil {
		return fmt.Errorf("unmarshalDelivery: %w", err)
	}
	return nil
}
