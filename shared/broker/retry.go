package broker

import (
	"context"
	"fmt"
	"strconv"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"go.uber.org/zap"

	"gitlab.com/w11ga/event-driven-ecommerce/shared/events"
)

// retryCtx is a package-level context that gets cancelled on shutdown.
// Set by the broker client when graceful shutdown begins.
var retryCtx, retryCancel = context.WithCancel(context.Background())

// CancelRetries signals all in-flight retry backoffs to abort immediately.
func CancelRetries() { retryCancel() }

// ctx alias for the backoff select
var ctx = retryCtx

const (
	headerRetryCount = "x-retry-count"
	headerOrigQueue  = "x-orig-queue"
)

// RetryHandler wraps a consumer handler function with exponential-backoff retry
// logic. On each failure it increments x-retry-count in the message headers.
// After maxRetries the message is NACKed without requeue, routing it to the DLQ.
type RetryHandler struct {
	inner      func(events.Event) error
	maxRetries int
	logger     *zap.Logger
}

// WithRetry returns a RetryHandler that retries handler up to maxRetries times
// using exponential back-off: 1s, 2s, 4s, ...
// Pass the result's Handle method to broker.Client.Consume.
func WithRetry(handler func(events.Event) error, maxRetries int, logger *zap.Logger) *RetryHandler {
	if maxRetries <= 0 {
		maxRetries = 3
	}
	return &RetryHandler{inner: handler, maxRetries: maxRetries, logger: logger}
}

// Handle implements the retry loop around the wrapped handler.
// It is called by the broker consumer goroutine with the raw AMQP delivery so
// that we can inspect and mutate headers before re-publishing.
func (r *RetryHandler) Handle(d amqp.Delivery, ch *amqp.Channel) {
	// Parse current retry count from headers.
	attempt := retryCountFromHeaders(d.Headers)

	var event events.Event
	if err := unmarshalDelivery(d, &event); err != nil {
		r.logger.Error("retry: unmarshal failed — sending to DLQ",
			zap.String("queue", d.RoutingKey),
			zap.Error(err),
		)
		_ = d.Nack(false, false)
		return
	}

	err := r.inner(event)
	if err == nil {
		_ = d.Ack(false)
		return
	}

	r.logger.Warn("retry: handler error",
		zap.String("event_id", event.ID),
		zap.String("type", event.Type),
		zap.Int("attempt", attempt+1),
		zap.Int("max", r.maxRetries),
		zap.Error(err),
	)

	if attempt >= r.maxRetries {
		r.logger.Error("retry: max retries exceeded — NACKing to DLQ",
			zap.String("event_id", event.ID),
			zap.Int("attempt", attempt),
		)
		_ = d.Nack(false, false) // no requeue → dead-letter exchange picks it up
		return
	}

	// Exponential back-off: 1s, 2s, 4s …
	backoff := time.Duration(1<<uint(attempt)) * time.Second
	r.logger.Info("retry: backing off before retry",
		zap.String("event_id", event.ID),
		zap.Duration("backoff", backoff),
	)
	// Context-aware sleep — doesn't block goroutine on shutdown
	timer := time.NewTimer(backoff)
	select {
	case <-timer.C:
	case <-ctx.Done():
		timer.Stop()
		_ = d.Nack(false, true) // requeue on context cancel
		return
	}

	// Re-publish with incremented retry count, then ack the original.
	if ch != nil {
		headers := copyHeaders(d.Headers)
		headers[headerRetryCount] = strconv.Itoa(attempt + 1)
		if orig, ok := d.Headers[headerOrigQueue].(string); ok {
			headers[headerOrigQueue] = orig
		} else {
			headers[headerOrigQueue] = d.RoutingKey
		}

		pub := amqp.Publishing{
			ContentType:   d.ContentType,
			DeliveryMode:  amqp.Persistent,
			Timestamp:     time.Now().UTC(),
			CorrelationId: d.CorrelationId,
			MessageId:     d.MessageId,
			Headers:       headers,
			Body:          d.Body,
		}
		if err := ch.Publish(exchangeName, d.RoutingKey, false, false, pub); err != nil {
			r.logger.Error("retry: re-publish failed — NACKing",
				zap.String("event_id", event.ID),
				zap.Error(fmt.Errorf("re-publish: %w", err)),
			)
			_ = d.Nack(false, false)
			return
		}
	}

	_ = d.Ack(false)
}

// retryCountFromHeaders reads x-retry-count from AMQP headers, defaulting to 0.
func retryCountFromHeaders(h amqp.Table) int {
	if h == nil {
		return 0
	}
	switch v := h[headerRetryCount].(type) {
	case int:
		return v
	case int32:
		return int(v)
	case int64:
		return int(v)
	case string:
		n, _ := strconv.Atoi(v)
		return n
	}
	return 0
}

// copyHeaders performs a shallow copy of an amqp.Table.
func copyHeaders(src amqp.Table) amqp.Table {
	dst := make(amqp.Table, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}
