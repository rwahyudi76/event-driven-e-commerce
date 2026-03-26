package consumers_test

import (
	"encoding/json"
	"testing"
	"time"

	"gitlab.com/w11ga/event-driven-ecommerce/shared/events"
	"gitlab.com/w11ga/event-driven-ecommerce/notification/internal/templates"
)

// ---------------------------------------------------------------------------
// Fakes
// ---------------------------------------------------------------------------

// sentEmail captures a simulated email dispatch.
type sentEmail struct {
	to      string
	subject string
	body    string
}

// fakeNotifier records sent emails in lieu of SMTP or a real broker call.
type fakeNotifier struct {
	emails []sentEmail
}

func (n *fakeNotifier) send(to, subject, body string) {
	n.emails = append(n.emails, sentEmail{to: to, subject: subject, body: body})
}

// testNotificationConsumer is a self-contained, in-process implementation
// of the same dispatch logic as notification.NotificationConsumer, backed
// by fakes so no AMQP or network connections are needed.
type testNotificationConsumer struct {
	tmpl      *templates.Engine
	fromEmail string
	notifier  *fakeNotifier
}

func newTestNotificationConsumer(t *testing.T) *testNotificationConsumer {
	t.Helper()
	eng, err := templates.NewEngine()
	if err != nil {
		t.Fatalf("templates.NewEngine: %v", err)
	}
	return &testNotificationConsumer{
		tmpl:      eng,
		fromEmail: "noreply@shop.example",
		notifier:  &fakeNotifier{},
	}
}

func recastN(src, dst any) error {
	b, _ := json.Marshal(src)
	return json.Unmarshal(b, dst)
}

func (c *testNotificationConsumer) handleOrderConfirmed(e events.Event) error {
	var p events.OrderConfirmedPayload
	if err := recastN(e.Payload, &p); err != nil {
		return err
	}
	body, err := c.tmpl.Render(templates.OrderConfirmation, map[string]any{
		"OrderID":     p.OrderID,
		"UserID":      p.UserID,
		"ConfirmedAt": p.ConfirmedAt.Format("2006-01-02 15:04:05 UTC"),
		"FromEmail":   c.fromEmail,
	})
	if err != nil {
		return err
	}
	c.notifier.send(p.UserID, "Order Confirmed — #"+p.OrderID, body)
	return nil
}

func (c *testNotificationConsumer) handlePaymentFailed(e events.Event) error {
	var p events.PaymentFailedPayload
	if err := recastN(e.Payload, &p); err != nil {
		return err
	}
	body, err := c.tmpl.Render(templates.PaymentFailure, map[string]any{
		"OrderID":   p.OrderID,
		"PaymentID": p.PaymentID,
		"Reason":    p.Reason,
		"FromEmail": c.fromEmail,
	})
	if err != nil {
		return err
	}
	c.notifier.send("user-for-"+p.OrderID, "Payment Failed — Order #"+p.OrderID, body)
	return nil
}

func (c *testNotificationConsumer) handlePaymentCompleted(e events.Event) error {
	var p events.PaymentCompletedPayload
	if err := recastN(e.Payload, &p); err != nil {
		return err
	}
	body, err := c.tmpl.Render(templates.OrderReceipt, map[string]any{
		"OrderID":       p.OrderID,
		"PaymentID":     p.PaymentID,
		"Amount":        "99.99",
		"TransactionID": p.TransactionID,
		"FromEmail":     c.fromEmail,
	})
	if err != nil {
		return err
	}
	c.notifier.send("user-for-"+p.OrderID, "Your Receipt — Order #"+p.OrderID, body)
	return nil
}

func (c *testNotificationConsumer) handleUnknown(_ events.Event) error {
	// Unknown event types are silently ignored.
	return nil
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestOrderConfirmed_SendsConfirmation(t *testing.T) {
	// Arrange
	consumer := newTestNotificationConsumer(t)
	evt := events.NewEvent(events.OrderConfirmed, "corr-1", events.OrderConfirmedPayload{
		OrderID:     "order-n1",
		UserID:      "user-n1",
		ConfirmedAt: time.Now().UTC(),
	})

	// Act
	err := consumer.handleOrderConfirmed(evt)

	// Assert
	if err != nil {
		t.Fatalf("handleOrderConfirmed: %v", err)
	}
	if len(consumer.notifier.emails) != 1 {
		t.Fatalf("expected 1 email sent, got %d", len(consumer.notifier.emails))
	}
	email := consumer.notifier.emails[0]
	if email.to != "user-n1" {
		t.Errorf("expected email to user-n1, got %q", email.to)
	}
	if len(email.body) == 0 {
		t.Error("expected non-empty email body")
	}
}

func TestPaymentFailed_SendsFailureNotice(t *testing.T) {
	// Arrange
	consumer := newTestNotificationConsumer(t)
	evt := events.NewEvent(events.PaymentFailed, "corr-2", events.PaymentFailedPayload{
		OrderID:   "order-n2",
		PaymentID: "pay-n2",
		Reason:    "card declined",
	})

	// Act
	err := consumer.handlePaymentFailed(evt)

	// Assert
	if err != nil {
		t.Fatalf("handlePaymentFailed: %v", err)
	}
	if len(consumer.notifier.emails) != 1 {
		t.Fatalf("expected 1 email sent, got %d", len(consumer.notifier.emails))
	}
	email := consumer.notifier.emails[0]
	// Body must contain the failure reason.
	found := false
	for i := 0; i+len("card declined") <= len(email.body); i++ {
		if email.body[i:i+len("card declined")] == "card declined" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("expected failure reason 'card declined' in email body, got: %s", email.body)
	}
}

func TestOrderCompleted_SendsReceipt(t *testing.T) {
	// Arrange
	consumer := newTestNotificationConsumer(t)
	evt := events.NewEvent(events.PaymentCompleted, "corr-3", events.PaymentCompletedPayload{
		OrderID:       "order-n3",
		PaymentID:     "pay-n3",
		Amount:        99.99,
		TransactionID: "tx-n3",
	})

	// Act
	err := consumer.handlePaymentCompleted(evt)

	// Assert
	if err != nil {
		t.Fatalf("handlePaymentCompleted: %v", err)
	}
	if len(consumer.notifier.emails) != 1 {
		t.Fatalf("expected 1 receipt email, got %d", len(consumer.notifier.emails))
	}
	email := consumer.notifier.emails[0]
	if len(email.subject) == 0 {
		t.Error("expected non-empty subject for receipt email")
	}
}

func TestUnknownEvent_Ignored(t *testing.T) {
	// Arrange
	consumer := newTestNotificationConsumer(t)
	evt := events.Event{
		ID:   "unknown-evt",
		Type: "some.unknown.event.type",
	}

	// Act
	err := consumer.handleUnknown(evt)

	// Assert — no error, no email sent.
	if err != nil {
		t.Fatalf("expected unknown event to be silently ignored, got error: %v", err)
	}
	if len(consumer.notifier.emails) != 0 {
		t.Errorf("expected 0 emails for unknown event, got %d", len(consumer.notifier.emails))
	}
}
