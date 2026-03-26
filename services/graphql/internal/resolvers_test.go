package internal

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.uber.org/zap"
)

// ---------------------------------------------------------------------------
// Fake downstream service helpers
// ---------------------------------------------------------------------------

// fakeSvc starts an httptest.Server that responds to requests based on the
// provided handler map (path → response body + status code).
type fakeSvcConfig struct {
	path       string
	statusCode int
	body       any
}

func startFakeSvc(t *testing.T, configs []fakeSvcConfig) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	for _, c := range configs {
		c := c
		mux.HandleFunc(c.path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(c.statusCode)
			_ = json.NewEncoder(w).Encode(c.body)
		})
	}
	return httptest.NewServer(mux)
}

// newTestResolver wires a Resolver against fake downstream HTTP servers.
func newTestResolver(t *testing.T, userURL, productURL, orderURL string) *Resolver {
	t.Helper()
	logger, _ := zap.NewDevelopment()
	client := NewServiceClient(ServiceURLs{
		User:    userURL,
		Product: productURL,
		Order:   orderURL,
		Payment: "http://unused",
	})
	return NewResolver(client, logger)
}

// authCtx attaches a dummy Bearer token to a context.
func authCtx() context.Context {
	return WithAuth(context.Background(), "Bearer test-token")
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestQuery_Me(t *testing.T) {
	// Arrange
	userSvc := startFakeSvc(t, []fakeSvcConfig{
		{
			path:       "/me",
			statusCode: http.StatusOK,
			body: map[string]any{
				"id": "u-1", "email": "alice@example.com",
				"name": "Alice", "created_at": "2025-01-01T00:00:00Z",
			},
		},
	})
	defer userSvc.Close()

	resolver := newTestResolver(t, userSvc.URL, "http://unused", "http://unused")

	// Act
	me, err := resolver.Me(authCtx())

	// Assert
	if err != nil {
		t.Fatalf("Me: unexpected error: %v", err)
	}
	if me.Email() != "alice@example.com" {
		t.Errorf("expected email alice@example.com, got %q", me.Email())
	}
}

func TestQuery_Products(t *testing.T) {
	// Arrange
	productSvc := startFakeSvc(t, []fakeSvcConfig{
		{
			path:       "/",
			statusCode: http.StatusOK,
			body: map[string]any{
				"products": []map[string]any{
					{"id": "p-1", "name": "Widget", "price": 9.99, "stock": 100},
				},
				"page": 1, "limit": 20, "total": 1,
			},
		},
	})
	defer productSvc.Close()

	resolver := newTestResolver(t, "http://unused", productSvc.URL, "http://unused")
	page := int32(1)
	limit := int32(20)

	// Act
	result, err := resolver.Products(authCtx(), struct {
		Page  *int32
		Limit *int32
	}{Page: &page, Limit: &limit})

	// Assert
	if err != nil {
		t.Fatalf("Products: unexpected error: %v", err)
	}
	if result.Total() != 1 {
		t.Errorf("expected total=1, got %d", result.Total())
	}
	products := result.Products()
	if len(products) != 1 {
		t.Fatalf("expected 1 product, got %d", len(products))
	}
	if products[0].Name() != "Widget" {
		t.Errorf("expected product name 'Widget', got %q", products[0].Name())
	}
}

func TestQuery_Order(t *testing.T) {
	// Arrange
	orderSvc := startFakeSvc(t, []fakeSvcConfig{
		{
			path:       "/order-abc",
			statusCode: http.StatusOK,
			body: map[string]any{
				"id": "order-abc", "user_id": "u-1",
				"status": "CONFIRMED", "total_amount": 29.99,
				"items": []map[string]any{},
			},
		},
	})
	defer orderSvc.Close()

	resolver := newTestResolver(t, "http://unused", "http://unused", orderSvc.URL)

	// Act
	order, err := resolver.Order(authCtx(), struct{ ID string }{ID: "order-abc"})

	// Assert
	if err != nil {
		t.Fatalf("Order: unexpected error: %v", err)
	}
	if order.Status() != "CONFIRMED" {
		t.Errorf("expected status=CONFIRMED, got %q", order.Status())
	}
}

func TestMutation_CreateOrder(t *testing.T) {
	// Arrange
	orderSvc := startFakeSvc(t, []fakeSvcConfig{
		{
			path:       "/",
			statusCode: http.StatusCreated,
			body: map[string]any{
				"id": "order-new", "user_id": "u-1",
				"status": "PENDING", "total_amount": 9.99,
				"items": []map[string]any{},
			},
		},
	})
	defer orderSvc.Close()

	resolver := newTestResolver(t, "http://unused", "http://unused", orderSvc.URL)

	// Act
	order, err := resolver.CreateOrder(authCtx(), struct {
		Items []orderItemInputDTO
	}{
		Items: []orderItemInputDTO{{ProductID: "p-1", Quantity: 1, Price: 9.99}},
	})

	// Assert
	if err != nil {
		t.Fatalf("CreateOrder: unexpected error: %v", err)
	}
	if order.Status() != "PENDING" {
		t.Errorf("expected status=PENDING, got %q", order.Status())
	}
}

func TestMutation_Login(t *testing.T) {
	// Arrange
	userSvc := startFakeSvc(t, []fakeSvcConfig{
		{
			path:       "/login",
			statusCode: http.StatusOK,
			body: map[string]any{
				"token":      "jwt-abc123",
				"expires_in": 3600,
				"user": map[string]any{
					"id": "u-1", "email": "alice@example.com",
					"name": "Alice", "created_at": "2025-01-01T00:00:00Z",
				},
			},
		},
	})
	defer userSvc.Close()

	resolver := newTestResolver(t, userSvc.URL, "http://unused", "http://unused")

	// Act
	resp, err := resolver.Login(authCtx(), struct {
		Email    string
		Password string
	}{Email: "alice@example.com", Password: "secret"})

	// Assert
	if err != nil {
		t.Fatalf("Login: unexpected error: %v", err)
	}
	if resp.Token() != "jwt-abc123" {
		t.Errorf("expected token=jwt-abc123, got %q", resp.Token())
	}
}

func TestMissingAuth_Error(t *testing.T) {
	// Arrange — downstream returns 401 when Authorization is missing.
	userSvc := startFakeSvc(t, []fakeSvcConfig{
		{
			path:       "/me",
			statusCode: http.StatusUnauthorized,
			body:       map[string]any{"error": "unauthorized"},
		},
	})
	defer userSvc.Close()

	resolver := newTestResolver(t, userSvc.URL, "http://unused", "http://unused")

	// Act — use a context without an auth token.
	_, err := resolver.Me(context.Background())

	// Assert — error must be returned (401 from downstream).
	if err == nil {
		t.Error("expected error for missing auth, got nil")
	}
}

func TestDownstreamError_Propagated(t *testing.T) {
	// Arrange — product service is completely down (bad URL).
	resolver := newTestResolver(t, "http://unused", fmt.Sprintf("http://127.0.0.1:%d", 19999), "http://unused")
	page := int32(1)
	limit := int32(20)

	// Act
	_, err := resolver.Products(authCtx(), struct {
		Page  *int32
		Limit *int32
	}{Page: &page, Limit: &limit})

	// Assert — transport-level error must propagate.
	if err == nil {
		t.Error("expected error when downstream service is unreachable, got nil")
	}
}
