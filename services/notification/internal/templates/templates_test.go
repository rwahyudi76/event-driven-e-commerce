package templates_test

import (
	"strings"
	"testing"

	"gitlab.com/w11ga/event-driven-ecommerce/notification/internal/templates"
)

// ---------------------------------------------------------------------------
// Helper
// ---------------------------------------------------------------------------

func contains(s, substr string) bool {
	return strings.Contains(s, substr)
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestTemplateInit_AllParse(t *testing.T) {
	// Arrange + Act
	eng, err := templates.NewEngine()

	// Assert — engine must initialise without errors.
	if err != nil {
		t.Fatalf("NewEngine returned error: %v", err)
	}
	if eng == nil {
		t.Fatal("NewEngine returned nil engine")
	}
}

func TestRender_OrderConfirmation(t *testing.T) {
	// Arrange
	eng, _ := templates.NewEngine()
	data := map[string]any{
		"OrderID":     "order-tmpl-1",
		"UserID":      "user-tmpl-1",
		"ConfirmedAt": "2026-03-26 12:00:00 UTC",
		"FromEmail":   "noreply@shop.example",
	}

	// Act
	body, err := eng.Render(templates.OrderConfirmation, data)

	// Assert
	if err != nil {
		t.Fatalf("Render OrderConfirmation: %v", err)
	}
	if !contains(body, "order-tmpl-1") {
		t.Error("expected order ID in rendered body")
	}
	if !contains(body, "ORDER CONFIRMED") {
		t.Error("expected ORDER CONFIRMED heading in body")
	}
	if !contains(body, "noreply@shop.example") {
		t.Error("expected FromEmail in rendered body")
	}
}

func TestRender_PaymentFailure(t *testing.T) {
	// Arrange
	eng, _ := templates.NewEngine()
	data := map[string]any{
		"OrderID":   "order-tmpl-2",
		"PaymentID": "pay-tmpl-2",
		"Reason":    "insufficient funds",
		"FromEmail": "noreply@shop.example",
	}

	// Act
	body, err := eng.Render(templates.PaymentFailure, data)

	// Assert
	if err != nil {
		t.Fatalf("Render PaymentFailure: %v", err)
	}
	if !contains(body, "PAYMENT FAILED") {
		t.Error("expected PAYMENT FAILED heading")
	}
	if !contains(body, "order-tmpl-2") {
		t.Error("expected order ID in failure body")
	}
	if !contains(body, "insufficient funds") {
		t.Error("expected failure reason in body")
	}
}

func TestRender_OrderReceipt(t *testing.T) {
	// Arrange
	eng, _ := templates.NewEngine()
	data := map[string]any{
		"OrderID":       "order-tmpl-3",
		"PaymentID":     "pay-tmpl-3",
		"Amount":        "149.99",
		"TransactionID": "tx-tmpl-3",
		"FromEmail":     "noreply@shop.example",
	}

	// Act
	body, err := eng.Render(templates.OrderReceipt, data)

	// Assert
	if err != nil {
		t.Fatalf("Render OrderReceipt: %v", err)
	}
	if !contains(body, "ORDER RECEIPT") {
		t.Error("expected ORDER RECEIPT heading")
	}
	if !contains(body, "149.99") {
		t.Error("expected amount in receipt body")
	}
	if !contains(body, "tx-tmpl-3") {
		t.Error("expected transaction ID in receipt body")
	}
}

func TestRender_MissingVariable_Default(t *testing.T) {
	// Arrange — omit the optional "UserID" variable; template should render
	// without panicking and produce an empty substitution for missing keys.
	eng, _ := templates.NewEngine()
	data := map[string]any{
		"OrderID":     "order-tmpl-4",
		// UserID intentionally omitted
		"ConfirmedAt": "2026-03-26 12:00:00 UTC",
		"FromEmail":   "noreply@shop.example",
	}

	// Act — Go's text/template renders missing map keys as "<no value>" by default.
	body, err := eng.Render(templates.OrderConfirmation, data)

	// Assert — rendering must not return an error; the body is non-empty.
	if err != nil {
		t.Fatalf("Render with missing variable returned error: %v", err)
	}
	if len(body) == 0 {
		t.Error("expected non-empty rendered body even with missing variable")
	}
	// The template still contains the order ID, which was provided.
	if !contains(body, "order-tmpl-4") {
		t.Error("expected order ID in body rendered with partial data")
	}
}

func TestRender_UnknownTemplate_ReturnsError(t *testing.T) {
	// Arrange
	eng, _ := templates.NewEngine()

	// Act
	_, err := eng.Render("non_existent_template", map[string]any{})

	// Assert
	if err == nil {
		t.Error("expected error when rendering unknown template name, got nil")
	}
}
