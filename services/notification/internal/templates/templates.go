package templates

import (
	"bytes"
	"fmt"
	"text/template"
)

// TemplateName is an enum for the three supported notification templates.
type TemplateName string

const (
	OrderConfirmation TemplateName = "order_confirmation"
	PaymentFailure    TemplateName = "payment_failure"
	OrderReceipt      TemplateName = "order_receipt"
)

// Engine holds all pre-parsed templates. Parse once at startup; render many times.
type Engine struct {
	templates map[TemplateName]*template.Template
}

// NewEngine parses all templates and returns a ready Engine.
// Returns an error if any template source is malformed.
func NewEngine() (*Engine, error) {
	e := &Engine{
		templates: make(map[TemplateName]*template.Template, 3),
	}

	defs := []struct {
		name   TemplateName
		source string
	}{
		{OrderConfirmation, orderConfirmationTmpl},
		{PaymentFailure, paymentFailureTmpl},
		{OrderReceipt, orderReceiptTmpl},
	}

	for _, d := range defs {
		t, err := template.New(string(d.name)).Parse(d.source)
		if err != nil {
			return nil, fmt.Errorf("templates.NewEngine: parse %s: %w", d.name, err)
		}
		e.templates[d.name] = t
	}

	return e, nil
}

// Render executes the named template with data and returns the rendered string.
func (e *Engine) Render(name TemplateName, data map[string]any) (string, error) {
	t, ok := e.templates[name]
	if !ok {
		return "", fmt.Errorf("templates.Render: unknown template %q", name)
	}

	var buf bytes.Buffer
	if err := t.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("templates.Render: execute %s: %w", name, err)
	}
	return buf.String(), nil
}

// ---- Template sources ------------------------------------------------------

const orderConfirmationTmpl = `
===========================================
  ORDER CONFIRMED
===========================================
From : {{.FromEmail}}

Hi there,

Great news! Your order has been confirmed.

  Order ID     : {{.OrderID}}
  User ID      : {{.UserID}}
  Confirmed At : {{.ConfirmedAt}}

We are now preparing your items for shipment.
You will receive another email once your order
is on its way.

Thank you for shopping with us!

---
This is an automated message. Please do not reply.
`

const paymentFailureTmpl = `
===========================================
  PAYMENT FAILED
===========================================
From : {{.FromEmail}}

Hi there,

Unfortunately, we were unable to process the
payment for your order.

  Order ID   : {{.OrderID}}
  Payment ID : {{.PaymentID}}
  Reason     : {{.Reason}}

What to do next:
  1. Check your payment details and try again.
  2. Contact your bank if the issue persists.
  3. Reach out to our support team if you need help.

Your order has been cancelled and no funds have
been charged.

We hope to see you again soon.

---
This is an automated message. Please do not reply.
`

const orderReceiptTmpl = `
===========================================
  ORDER RECEIPT
===========================================
From : {{.FromEmail}}

Hi there,

Thank you for your purchase! Here is your receipt.

  Order ID       : {{.OrderID}}
  Payment ID     : {{.PaymentID}}
  Transaction ID : {{.TransactionID}}
  Amount Paid    : ${{.Amount}}

Your order is confirmed and will be processed shortly.
Keep this email as proof of your payment.

If you have any questions, contact our support team
with your Order ID.

Thank you for choosing us!

---
This is an automated message. Please do not reply.
`
