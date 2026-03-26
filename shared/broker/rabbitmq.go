package broker

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"go.uber.org/zap"

	"gitlab.com/w11ga/event-driven-ecommerce/shared/events"
)

const (
	exchangeName = "ecommerce.events"
	exchangeType = "topic"
	dlxSuffix    = ".dlx"
	dlqSuffix    = ".dlq"
)

// Client wraps an AMQP connection and channel for publishing and consuming
// domain events.
type Client struct {
	conn        *amqp.Connection
	channel     *amqp.Channel
	logger      *zap.Logger
	url         string
	reconnectMu sync.Mutex
	closed      bool
	closeChan   chan *amqp.Error
}

// New connects to RabbitMQ with up to 3 attempts using exponential back-off,
// declares the primary topic exchange, and returns a ready Client.
func New(url string, logger *zap.Logger) (*Client, error) {
	c := &Client{url: url, logger: logger}
	if err := c.connect(); err != nil {
		return nil, err
	}
	c.monitorConnection()
	return c, nil
}

// connect attempts to establish a connection with exponential back-off.
func (c *Client) connect() error {
	const maxAttempts = 3
	var lastErr error

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		conn, err := amqp.Dial(c.url)
		if err != nil {
			lastErr = err
			wait := time.Duration(attempt*attempt) * time.Second
			c.logger.Warn("rabbitmq connection failed, retrying",
				zap.Int("attempt", attempt),
				zap.Duration("wait", wait),
				zap.Error(err),
			)
			time.Sleep(wait)
			continue
		}

		ch, err := conn.Channel()
		if err != nil {
			_ = conn.Close()
			lastErr = err
			continue
		}

		if err := ch.ExchangeDeclare(
			exchangeName,
			exchangeType,
			true,  // durable
			false, // auto-delete
			false, // internal
			false, // no-wait
			nil,
		); err != nil {
			_ = conn.Close()
			lastErr = err
			continue
		}

		c.conn = conn
		c.channel = ch
		c.logger.Info("rabbitmq connected", zap.String("url", c.url))
		return nil
	}

	return fmt.Errorf("rabbitmq: failed after %d attempts: %w", maxAttempts, lastErr)
}

// monitorConnection sets up a goroutine that listens for connection-close
// notifications from the AMQP broker and triggers reconnect automatically.
func (c *Client) monitorConnection() {
	c.closeChan = make(chan *amqp.Error, 1)
	c.conn.NotifyClose(c.closeChan)
	go func() {
		err := <-c.closeChan
		if err != nil && !c.closed {
			c.logger.Warn("RabbitMQ connection lost, attempting reconnect...", zap.Error(err))
			c.reconnect()
		}
	}()
}

// reconnect attempts to re-establish the AMQP connection up to 10 times with
// linear back-off (2s, 4s, 6s, …). On success it re-arms monitorConnection.
func (c *Client) reconnect() {
	c.reconnectMu.Lock()
	defer c.reconnectMu.Unlock()

	for attempt := 1; attempt <= 10; attempt++ {
		backoff := time.Duration(attempt) * 2 * time.Second
		time.Sleep(backoff)

		conn, err := amqp.Dial(c.url)
		if err != nil {
			c.logger.Warn("reconnect attempt failed", zap.Int("attempt", attempt), zap.Error(err))
			continue
		}

		ch, err := conn.Channel()
		if err != nil {
			_ = conn.Close()
			c.logger.Warn("reconnect: channel open failed", zap.Int("attempt", attempt), zap.Error(err))
			continue
		}

		c.conn = conn
		c.channel = ch
		c.monitorConnection()
		c.logger.Info("RabbitMQ reconnected", zap.Int("attempts", attempt))
		return
	}
	c.logger.Error("RabbitMQ reconnect failed after 10 attempts")
}

// Publish serialises an Event and publishes it to the topic exchange with the
// given routing key (e.g. "order.created").
func (c *Client) Publish(ctx context.Context, event events.Event, routingKey string) error {
	body, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("broker.Publish: marshal: %w", err)
	}

	msg := amqp.Publishing{
		ContentType:   "application/json",
		DeliveryMode:  amqp.Persistent,
		Timestamp:     time.Now().UTC(),
		CorrelationId: event.CorrelationID,
		MessageId:     event.ID,
		Body:          body,
	}

	if err := c.channel.PublishWithContext(ctx,
		exchangeName,
		routingKey,
		false, // mandatory
		false, // immediate
		msg,
	); err != nil {
		return fmt.Errorf("broker.Publish: publish: %w", err)
	}

	c.logger.Debug("event published",
		zap.String("type", event.Type),
		zap.String("routing_key", routingKey),
		zap.String("event_id", event.ID),
	)
	return nil
}

// DeclareQueue declares a durable queue bound to the exchange with the given
// routing key. It also declares a dead-letter exchange and queue for messages
// that exceed the retry limit.
func (c *Client) DeclareQueue(queueName, routingKey string) (amqp.Queue, error) {
	// Dead-letter exchange for the queue.
	dlxName := queueName + dlxSuffix
	if err := c.channel.ExchangeDeclare(dlxName, "direct", true, false, false, false, nil); err != nil {
		return amqp.Queue{}, fmt.Errorf("broker.DeclareQueue: dlx: %w", err)
	}

	// Dead-letter queue.
	dlqName := queueName + dlqSuffix
	if _, err := c.channel.QueueDeclare(dlqName, true, false, false, false, nil); err != nil {
		return amqp.Queue{}, fmt.Errorf("broker.DeclareQueue: dlq declare: %w", err)
	}
	if err := c.channel.QueueBind(dlqName, queueName, dlxName, false, nil); err != nil {
		return amqp.Queue{}, fmt.Errorf("broker.DeclareQueue: dlq bind: %w", err)
	}

	// Primary queue with DLX configured.
	args := amqp.Table{
		"x-dead-letter-exchange": dlxName,
		"x-message-ttl":          int32(30000), // 30 s before dead-lettering
	}
	q, err := c.channel.QueueDeclare(queueName, true, false, false, false, args)
	if err != nil {
		return amqp.Queue{}, fmt.Errorf("broker.DeclareQueue: declare: %w", err)
	}

	if err := c.channel.QueueBind(queueName, routingKey, exchangeName, false, nil); err != nil {
		return amqp.Queue{}, fmt.Errorf("broker.DeclareQueue: bind: %w", err)
	}

	return q, nil
}

// Consume starts a consumer on the given queue, deserialises each delivery
// into an Event, and calls handler in a goroutine. Messages that fail
// deserialisation are nacked without requeue (go to DLQ).
// The handler receives a context with a 30-second deadline per message.
func (c *Client) Consume(queueName, routingKey string, handler func(context.Context, events.Event) error) error {
	if _, err := c.DeclareQueue(queueName, routingKey); err != nil {
		return err
	}

	// One message at a time — fair dispatch.
	if err := c.channel.Qos(1, 0, false); err != nil {
		return fmt.Errorf("broker.Consume: qos: %w", err)
	}

	deliveries, err := c.channel.Consume(
		queueName,
		"",    // consumer tag (auto-generated)
		false, // auto-ack
		false, // exclusive
		false, // no-local
		false, // no-wait
		nil,
	)
	if err != nil {
		return fmt.Errorf("broker.Consume: start: %w", err)
	}

	go func() {
		for d := range deliveries {
			var event events.Event
			if err := json.Unmarshal(d.Body, &event); err != nil {
				c.logger.Error("broker.Consume: unmarshal failed, nacking",
					zap.String("queue", queueName),
					zap.Error(err),
				)
				_ = d.Nack(false, false)
				continue
			}

			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			err := handler(ctx, event)
			cancel()
			if err != nil {
				c.logger.Error("broker.Consume: handler error, nacking with requeue",
					zap.String("event_id", event.ID),
					zap.String("type", event.Type),
					zap.Error(err),
				)
				_ = d.Nack(false, true) // requeue once; DLX handles repeated failures
			} else {
				_ = d.Ack(false)
			}
		}
	}()

	c.logger.Info("consumer started",
		zap.String("queue", queueName),
		zap.String("routing_key", routingKey),
	)
	return nil
}

// Close shuts down the channel and connection gracefully.
// It marks the client as closed so the connection monitor does not attempt
// to reconnect after an intentional shutdown.
func (c *Client) Close() {
	c.reconnectMu.Lock()
	c.closed = true
	c.reconnectMu.Unlock()

	if c.channel != nil {
		_ = c.channel.Close()
	}
	if c.conn != nil {
		_ = c.conn.Close()
	}
	c.logger.Info("rabbitmq connection closed")
}

// Ping returns an error if the underlying AMQP connection is no longer alive.
func (c *Client) Ping() error {
	if c.conn == nil || c.conn.IsClosed() {
		return fmt.Errorf("rabbitmq: connection is closed")
	}
	return nil
}
