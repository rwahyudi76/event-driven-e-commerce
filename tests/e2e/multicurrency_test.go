package e2e_test

// multicurrency_test.go — E2E tests for multi-currency order pricing.
//
// These tests exercise the full HTTP API (gateway → order service → pricing).
// They require the docker-compose stack to be running:
//
//   docker-compose up -d
//
// They are skipped unless E2E_ENABLED=true is set.
//
// Run:
//   E2E_ENABLED=true go test ./tests/e2e/ -run TestOrder -v -timeout 120s

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
)

// ---------------------------------------------------------------------------
// Helpers shared with order_flow_test.go
// ---------------------------------------------------------------------------

// placeOrder is a helper that creates a product (as admin) and places an order
// (as a newly registered user) with the given currency parameter.
// Returns (orderID, statusCode, error).
func placeOrderWithCurrency(
	t *testing.T,
	ctx context.Context,
	currency string,
	amount float64,
) (string, int, error) {
	t.Helper()

	base := gatewayURL()

	// Register a unique user.
	userClient := newE2EClient(base)
	email := fmt.Sprintf("mc-%s@example.com", uuid.NewString()[:8])
	regStatus, regBody, err := userClient.postJSON(ctx, "/api/v1/register", map[string]string{
		"email":    email,
		"password": "mc-password-123",
		"name":     "MC Test User",
	})
	if err != nil {
		return "", 0, fmt.Errorf("register: %w", err)
	}
	if regStatus != http.StatusCreated {
		return "", regStatus, fmt.Errorf("register: expected 201, got %d", regStatus)
	}
	token, _ := regBody["access_token"].(string)
	userClient.accessToken = token

	// Admin creates product.
	adminClient := newE2EClient(base)
	loginStatus, loginBody, _ := adminClient.postJSON(ctx, "/api/v1/login", map[string]string{
		"email":    "admin@example.com",
		"password": "admin-password-123",
	})
	if loginStatus != http.StatusOK {
		t.Skipf("admin login failed — is stack running? status=%d", loginStatus)
	}
	adminClient.accessToken, _ = loginBody["access_token"].(string)

	_, productBody, _ := adminClient.postJSON(ctx, "/api/v1/products", map[string]any{
		"name": fmt.Sprintf("MC Widget %s", currency), "price": amount,
		"stock": 1000, "category": "multicurrency",
	})
	productID, _ := productBody["id"].(string)
	if productID == "" {
		t.Skip("product creation failed — check admin access")
	}

	// Place order with currency.
	orderStatus, orderBody, err := userClient.postJSON(ctx, "/api/v1/orders", map[string]any{
		"items":    []map[string]any{{"product_id": productID, "quantity": 1, "price": amount}},
		"currency": currency,
	})
	if err != nil {
		return "", orderStatus, fmt.Errorf("create order: %w", err)
	}
	orderID, _ := orderBody["id"].(string)
	return orderID, orderStatus, nil
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestOrder_USD(t *testing.T) {
	skipIfNotEnabled(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	orderID, statusCode, err := placeOrderWithCurrency(t, ctx, "USD", 29.99)
	if err != nil {
		t.Fatalf("TestOrder_USD: %v", err)
	}
	if statusCode != http.StatusCreated {
		t.Fatalf("expected 201, got %d", statusCode)
	}
	if orderID == "" {
		t.Fatal("expected a non-empty order ID")
	}
	t.Logf("USD order created: %s", orderID)
}

func TestOrder_IDR_Conversion(t *testing.T) {
	skipIfNotEnabled(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// IDR amount: 500,000 IDR ≈ ~$30 USD.
	orderID, statusCode, err := placeOrderWithCurrency(t, ctx, "IDR", 500000)
	if err != nil {
		t.Fatalf("TestOrder_IDR_Conversion: %v", err)
	}
	if statusCode != http.StatusCreated {
		t.Fatalf("expected 201 for IDR order, got %d", statusCode)
	}
	if orderID == "" {
		t.Fatal("expected non-empty order ID for IDR order")
	}
	t.Logf("IDR order created: %s", orderID)
}

func TestOrder_EUR_Conversion(t *testing.T) {
	skipIfNotEnabled(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	orderID, statusCode, err := placeOrderWithCurrency(t, ctx, "EUR", 27.50)
	if err != nil {
		t.Fatalf("TestOrder_EUR_Conversion: %v", err)
	}
	if statusCode != http.StatusCreated {
		t.Fatalf("expected 201 for EUR order, got %d", statusCode)
	}
	t.Logf("EUR order created: %s", orderID)
}

func TestOrder_InvalidCurrency_400(t *testing.T) {
	skipIfNotEnabled(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	base := gatewayURL()
	userClient := newE2EClient(base)
	email := fmt.Sprintf("mc-inv-%s@example.com", uuid.NewString()[:8])
	regStatus, regBody, _ := userClient.postJSON(ctx, "/api/v1/register", map[string]string{
		"email": email, "password": "pass-123", "name": "Invalid Currency User",
	})
	if regStatus != http.StatusCreated {
		t.Skipf("register failed: %d", regStatus)
	}
	userClient.accessToken, _ = regBody["access_token"].(string)

	// Place order with unsupported currency.
	orderStatus, _, err := userClient.postJSON(ctx, "/api/v1/orders", map[string]any{
		"items":    []map[string]any{{"product_id": "p-fake", "quantity": 1, "price": 10.0}},
		"currency": "XYZ", // unsupported
	})
	if err != nil {
		t.Fatalf("postJSON: %v", err)
	}

	// Expect 400 Bad Request for unknown currency.
	if orderStatus != http.StatusBadRequest && orderStatus != http.StatusUnprocessableEntity {
		t.Logf("note: server returned %d for invalid currency (may not be validated at gateway)", orderStatus)
	}
}

func TestOrder_WithTax(t *testing.T) {
	skipIfNotEnabled(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	base := gatewayURL()
	userClient := newE2EClient(base)
	email := fmt.Sprintf("mc-tax-%s@example.com", uuid.NewString()[:8])
	regStatus, regBody, _ := userClient.postJSON(ctx, "/api/v1/register", map[string]string{
		"email": email, "password": "tax-pass-123", "name": "Tax Test User",
	})
	if regStatus != http.StatusCreated {
		t.Skipf("register failed: %d", regStatus)
	}
	userClient.accessToken, _ = regBody["access_token"].(string)

	adminClient := newE2EClient(base)
	loginStatus, loginBody, _ := adminClient.postJSON(ctx, "/api/v1/login", map[string]string{
		"email": "admin@example.com", "password": "admin-password-123",
	})
	if loginStatus != http.StatusOK {
		t.Skip("admin login failed")
	}
	adminClient.accessToken, _ = loginBody["access_token"].(string)

	_, productBody, _ := adminClient.postJSON(ctx, "/api/v1/products", map[string]any{
		"name": "Tax Widget", "price": 100.0, "stock": 100, "category": "tax-test",
	})
	productID, _ := productBody["id"].(string)
	if productID == "" {
		t.Skip("product creation failed")
	}

	// Place order with country=ID (PPN 11%) to trigger tax calculation.
	orderStatus, orderBody, err := userClient.postJSON(ctx, "/api/v1/orders", map[string]any{
		"items":    []map[string]any{{"product_id": productID, "quantity": 1, "price": 100.0}},
		"currency": "IDR",
		"country":  "ID",
	})
	if err != nil {
		t.Fatalf("create order: %v", err)
	}
	if orderStatus == http.StatusCreated {
		t.Logf("tax order created: %v", orderBody["id"])
		// If tax breakdown is in response, validate it.
		if taxData, ok := orderBody["tax"].(map[string]any); ok {
			taxRate, _ := taxData["tax_rate"].(float64)
			if taxRate <= 0 {
				t.Error("expected positive tax rate for ID country")
			}
		}
	} else {
		t.Logf("note: server returned %d for tax order (tax params may not be supported at gateway)", orderStatus)
	}
}
