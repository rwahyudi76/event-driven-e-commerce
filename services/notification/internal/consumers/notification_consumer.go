package consumers

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"gitlab.com/w11ga/event-driven-ecommerce/shared/broker"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/config"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/events"
	"gitlab.com/w11ga/event-driven-ecommerce/notification/internal/templates"
)

// NotificationConsumer subscribes to order and payment events and dispatches
// simulated email notifications using the template engine.
type NotificationConsumer struct {
	mq     *broker.Client
	tmpl   *templates.Engine
	cfg    *config.NotificationConfig
	logger *zap.Logger
}

// NewNotificationConsumer returns a wired NotificationConsumer.
func NewNotificationConsumer(
	mq *broker.Client,
	tmpl *templates.Engine,
	cfg *config.NotificationConfig,
	logger *zap.Logger,
) *NotificationConsumer {
	return &NotificationConsumer{mq: mq, tmpl: tmpl, cfg: cfg, logger: logger}
}

// RegisterConsumers wires all three queue bindings to the broker.
func (c *NotificationConsumer) RegisterConsumers() error {
	bindings := []struct {
		queue      string
		routingKey string
		handler    func(context.Context, events.Event) error
	}{
		{"notification.order.confirmed", events.OrderConfirmed, c.handleOrderConfirmed},
		{"notification.payment.failed", events.PaymentFailed, c.handlePaymentFailed},
		{"notification.payment.completed", events.PaymentCompleted, c.handlePaymentCompleted},
	}

	for _, b := range bindings {
		if err := c.mq.Consume(b.queue, b.routingKey, b.handler); err != nil {
			return fmt.Errorf("NotificationConsumer: register %s: %w", b.queue, err)
		}
	}

	c.logger.Info("notification consumers registered", zap.Int("count", len(bindings)))
	return nil
}

// handleOrderConfirmed consumes order.confirmed → sends an order confirmation email.
func (c *NotificationConsumer) handleOrderConfirmed(_ context.Context, e events.Event) error {
	var payload events.OrderConfirmedPayload
	if err := recast(e.Payload, &payload); err != nil {
		c.logger.Error("notification: unmarshal order.confirmed", zap.Error(err))
		return err
	}

	body, err := c.tmpl.Render(templates.OrderConfirmation, map[string]any{
		"OrderID":     payload.OrderID,
		"UserID":      payload.UserID,
		"ConfirmedAt": payload.ConfirmedAt.Format("2006-01-02 15:04:05 UTC"),
		"FromEmail":   c.cfg.FromEmail,
	})
	if err != nil {
		c.logger.Error("notification: render order_confirmation template",
			zap.String("order_id", payload.OrderID),
			zap.Error(err),
		)
		return err
	}

	c.sendSimulatedEmail(payload.UserID, "Order Confirmed — #"+payload.OrderID, body)
	c.logger.Info("notification: order confirmation sent",
		zap.String("order_id", payload.OrderID),
		zap.String("user_id", payload.UserID),
		zap.String("correlation_id", e.CorrelationID),
	)
	return nil
}

// handlePaymentFailed consumes payment.failed → sends a payment failure notice.
func (c *NotificationConsumer) handlePaymentFailed(_ context.Context, e events.Event) error {
	var payload events.PaymentFailedPayload
	if err := recast(e.Payload, &payload); err != nil {
		c.logger.Error("notification: unmarshal payment.failed", zap.Error(err))
		return err
	}

	body, err := c.tmpl.Render(templates.PaymentFailure, map[string]any{
		"OrderID":   payload.OrderID,
		"PaymentID": payload.PaymentID,
		"Reason":    payload.Reason,
		"FromEmail": c.cfg.FromEmail,
	})
	if err != nil {
		c.logger.Error("notification: render payment_failure template",
			zap.String("order_id", payload.OrderID),
			zap.Error(err),
		)
		return err
	}

	// UserID is not in PaymentFailedPayload; log with order context only.
	c.sendSimulatedEmail("(user for order "+payload.OrderID+")", "Payment Failed — Order #"+payload.OrderID, body)
	c.logger.Info("notification: payment failure notice sent",
		zap.String("order_id", payload.OrderID),
		zap.String("payment_id", payload.PaymentID),
		zap.String("reason", payload.Reason),
	)
	return nil
}

// handlePaymentCompleted consumes payment.completed → sends an order receipt.
func (c *NotificationConsumer) handlePaymentCompleted(_ context.Context, e events.Event) error {
	var payload events.PaymentCompletedPayload
	if err := recast(e.Payload, &payload); err != nil {
		c.logger.Error("notification: unmarshal payment.completed", zap.Error(err))
		return err
	}

	body, err := c.tmpl.Render(templates.OrderReceipt, map[string]any{
		"OrderID":       payload.OrderID,
		"PaymentID":     payload.PaymentID,
		"Amount":        fmt.Sprintf("%.2f", payload.Amount),
		"TransactionID": payload.TransactionID,
		"FromEmail":     c.cfg.FromEmail,
	})
	if err != nil {
		c.logger.Error("notification: render order_receipt template",
			zap.String("order_id", payload.OrderID),
			zap.Error(err),
		)
		return err
	}

	c.sendSimulatedEmail("(user for order "+payload.OrderID+")", "Your Receipt — Order #"+payload.OrderID, body)
	c.logger.Info("notification: order receipt sent",
		zap.String("order_id", payload.OrderID),
		zap.String("payment_id", payload.PaymentID),
		zap.Float64("amount", payload.Amount),
	)

	// Publish notification.sent acknowledgement.
	ackEvt := events.NewEvent(events.NotificationSent, e.CorrelationID, events.NotificationSentPayload{
		OrderID:   payload.OrderID,
		Channel:   "email",
		MessageID: uuid.NewString(),
	})
	if err := c.mq.Publish(context.Background(), ackEvt, events.NotificationSent); err != nil {
		c.logger.Warn("notification: publish notification.sent failed", zap.Error(err))
		// Non-fatal — the email was already sent.
	}

	return nil
}

// sendSimulatedEmail logs the email as a structured message in lieu of
// an actual SMTP send. In production this would call gomail or net/smtp.
func (c *NotificationConsumer) sendSimulatedEmail(to, subject, body string) {
	c.logger.Info("--- SIMULATED EMAIL ---",
		zap.String("to", to),
		zap.String("from", c.cfg.FromEmail),
		zap.String("subject", subject),
		zap.String("body_preview", truncate(body, 200)),
	)
}

// recast round-trips an any payload through JSON into dst.
func recast(src any, dst any) error {
	b, err := json.Marshal(src)
	if err != nil {
		return fmt.Errorf("recast marshal: %w", err)
	}
	return json.Unmarshal(b, dst)
}

// truncate shortens s to at most n runes for preview logging.
func truncate(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n]) + "..."
}
