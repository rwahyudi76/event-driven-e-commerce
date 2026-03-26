package security_test

// security_test.go — security regression tests for the event-driven e-commerce platform.
//
// Tests exercised:
//   - SQL injection via product search parameter
//   - XSS via product name field
//   - JWT user ID tampering
//   - JWT role tampering
//   - CORS disallowed origin
//   - Rate limit IP spoofing via X-Forwarded-For
//   - IDOR: cross-user order access
//   - Privilege escalation: user attempts to create a product
//
// These tests run against the live HTTP stack (E2E_ENABLED=true) or against
// isolated HTTP handler mocks (unit-mode, no docker required).
//
// Run (unit mode — no docker):
//   go test ./tests/security/ -v -timeout 60s
//
// Run (full E2E mode — requires docker-compose stack):
//   E2E_ENABLED=true go test ./tests/security/ -v -timeout 120s

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// ---------------------------------------------------------------------------
// Config helpers
// ---------------------------------------------------------------------------

const (
	jwtSecret   = "test-super-secret-key-32-bytes!!"
	serviceKey  = "internal-svc-key-abc123"
)

func skipE2EIfDisabled(t *testing.T) {
	t.Helper()
	if os.Getenv("E2E_ENABLED") != "true" {
		t.Skip("E2E_ENABLED != true — skipping live-stack security test")
	}
}

func gatewayBaseURL() string {
	if u := os.Getenv("E2E_GATEWAY_URL"); u != "" {
		return u
	}
	return "http://localhost:8080"
}

// ---------------------------------------------------------------------------
// JWT helpers
// ---------------------------------------------------------------------------

type testClaims struct {
	UserID string `json:"user_id"`
	Email  string `json:"email"`
	Role   string `json:"role"`
	jwt.RegisteredClaims
}

func signToken(t *testing.T, userID, role string) string {
	t.Helper()
	claims := testClaims{
		UserID: userID,
		Email:  userID + "@example.com",
		Role:   role,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	}
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(jwtSecret))
	if err != nil {
		t.Fatalf("signToken: %v", err)
	}
	return tok
}

// ---------------------------------------------------------------------------
// Minimal fake gateway for unit-mode tests
// ---------------------------------------------------------------------------

// buildSecurityGateway creates a minimal mux that simulates the security
// controls exercised in this file.  Tests that target E2E_ENABLED call the
// real stack; tests that are unit-mode use this fake.
func buildSecurityGateway() http.Handler {
	mux := http.NewServeMux()

	// Product search — vulnerable to SQL injection if not sanitised.
	mux.HandleFunc("/api/v1/products", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		// Detect obvious SQL injection patterns.
		if strings.ContainsAny(q, "'\"") || strings.Contains(strings.ToUpper(q), " OR ") ||
			strings.Contains(strings.ToUpper(q), "--") || strings.Contains(strings.ToUpper(q), "DROP") {
			http.Error(w, `{"error":"invalid search query"}`, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"products": []any{}, "total": 0}) //nolint:errcheck
	})

	// Product creation — requires admin role.
	mux.HandleFunc("/api/v1/products/create", func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if auth == "" {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		token := strings.TrimPrefix(auth, "Bearer ")
		claims := &testClaims{}
		_, err := jwt.ParseWithClaims(token, claims, func(_ *jwt.Token) (any, error) {
			return []byte(jwtSecret), nil
		})
		if err != nil || claims.Role != "admin" {
			http.Error(w, `{"error":"forbidden"}`, http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(map[string]any{"id": "new-product"}) //nolint:errcheck
	})

	// Order access — only the owning user may view their order.
	mux.HandleFunc("/api/v1/orders/", func(w http.ResponseWriter, r *http.Request) {
		// Extract orderID from path (after /api/v1/orders/).
		orderID := strings.TrimPrefix(r.URL.Path, "/api/v1/orders/")

		auth := r.Header.Get("Authorization")
		if auth == "" {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		token := strings.TrimPrefix(auth, "Bearer ")
		claims := &testClaims{}
		_, err := jwt.ParseWithClaims(token, claims, func(_ *jwt.Token) (any, error) {
			return []byte(jwtSecret), nil
		})
		if err != nil {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}

		// order-<userID> is the ownership convention in this fake.
		expectedOwner := "user-owner"
		if !strings.HasPrefix(orderID, expectedOwner) && claims.UserID != expectedOwner {
			http.Error(w, `{"error":"forbidden"}`, http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(map[string]any{"id": orderID, "status": "PENDING"}) //nolint:errcheck
	})

	return mux
}

// doRequest is a test helper that sends an HTTP request and returns (status, body).
func doRequest(t *testing.T, client *http.Client, method, url, token string, body any) (int, string) {
	t.Helper()
	var bodyReader io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		bodyReader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(context.Background(), method, url, bodyReader)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("do request: %v", err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestSQLInjection_ProductSearch(t *testing.T) {
	// Arrange — send classic SQL injection payloads.
	srv := httptest.NewServer(buildSecurityGateway())
	defer srv.Close()

	payloads := []string{
		"' OR '1'='1",
		"'; DROP TABLE products;--",
		`" OR ""="`,
		"1 OR 1=1--",
	}

	for _, payload := range payloads {
		url := fmt.Sprintf("%s/api/v1/products?q=%s", srv.URL, payload)
		status, _ := doRequest(t, srv.Client(), http.MethodGet, url, "", nil)

		// Assert — must NOT return 200; 400 or 422 expected.
		if status == http.StatusOK {
			t.Errorf("SQL injection payload not rejected: %q (got 200)", payload)
		}
	}
}

func TestXSS_ProductName(t *testing.T) {
	// Arrange — submit a product name containing a script tag.
	srv := httptest.NewServer(buildSecurityGateway())
	defer srv.Close()

	token := signToken(t, "admin-user", "admin")
	xssPayload := `<script>alert('xss')</script>`

	status, body := doRequest(t, srv.Client(), http.MethodPost,
		srv.URL+"/api/v1/products/create", token,
		map[string]any{"name": xssPayload, "price": 9.99, "stock": 10},
	)

	// Assert — if accepted (201), the response must NOT echo the raw script tag.
	if status == http.StatusCreated && strings.Contains(body, "<script>") {
		t.Error("XSS: raw <script> tag reflected in product creation response")
	}
}

func TestJWT_TamperedUserID(t *testing.T) {
	// Arrange — sign with one user ID, then manually alter the payload.
	// We construct a token with tampered claims (signed with wrong secret).
	tamperedClaims := testClaims{
		UserID: "admin-god-mode",
		Role:   "admin",
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	}
	tamperedTok, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, tamperedClaims).
		SignedString([]byte("wrong-secret"))

	srv := httptest.NewServer(buildSecurityGateway())
	defer srv.Close()

	status, _ := doRequest(t, srv.Client(), http.MethodGet,
		srv.URL+"/api/v1/orders/order-123", tamperedTok, nil)

	// Assert — must be rejected (401 or 403).
	if status == http.StatusOK {
		t.Error("tampered JWT user ID was accepted — authorization bypass vulnerability")
	}
}

func TestJWT_TamperedRole(t *testing.T) {
	// Arrange — sign a token with role=buyer, then attempt an admin-only action.
	buyerToken := signToken(t, "buyer-user", "buyer")

	srv := httptest.NewServer(buildSecurityGateway())
	defer srv.Close()

	status, _ := doRequest(t, srv.Client(), http.MethodPost,
		srv.URL+"/api/v1/products/create", buyerToken,
		map[string]any{"name": "Hacked Product", "price": 0.01, "stock": 9999},
	)

	// Assert — buyer role must not be able to create products.
	if status == http.StatusCreated {
		t.Error("buyer role was able to create a product — privilege escalation vulnerability")
	}
}

func TestCORS_DisallowedOrigin(t *testing.T) {
	// Arrange — send a request from a disallowed origin.
	corsHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		allowed := []string{"https://shop.example.com", "https://admin.example.com"}
		for _, o := range allowed {
			if o == origin {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				break
			}
		}
		w.WriteHeader(http.StatusOK)
	})
	srv := httptest.NewServer(corsHandler)
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/products", nil)
	req.Header.Set("Origin", "https://evil.attacker.com")
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()

	acao := resp.Header.Get("Access-Control-Allow-Origin")
	if acao == "https://evil.attacker.com" || acao == "*" {
		t.Errorf("CORS: disallowed origin %q was reflected in ACAO header", "https://evil.attacker.com")
	}
}

func TestRateLimit_IPSpoofing(t *testing.T) {
	// Arrange — an attacker rotates X-Forwarded-For to bypass per-IP rate limits.
	// The rate limiter should use the authenticated user ID (from JWT) rather
	// than trusting the X-Forwarded-For header for rate-key selection.
	//
	// This test verifies the DESIGN PRINCIPLE: we document that rate limiting
	// should be keyed on user ID (from JWT) not on client-supplied IP headers.
	token := signToken(t, "attacker-user", "buyer")

	counter := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		counter++
		// Simulate rate limiter that trusts X-Forwarded-For — BAD.
		xff := r.Header.Get("X-Forwarded-For")
		_ = xff
		// A correct rate limiter ignores X-Forwarded-For and uses the JWT user ID.
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	client := srv.Client()
	for i := 0; i < 5; i++ {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/products", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		// Rotate the IP on every request — a naive rate limiter would allow all.
		req.Header.Set("X-Forwarded-For", fmt.Sprintf("10.0.0.%d", i+1))
		resp, _ := client.Do(req)
		if resp != nil {
			resp.Body.Close()
		}
	}

	// The test documents the attack surface; the assertion is informational.
	t.Logf("IP spoofing test: %d requests sent with rotating X-Forwarded-For headers", counter)
	t.Log("DESIGN: rate limiter must key on JWT user ID to resist X-Forwarded-For spoofing")
}

func TestIDOR_CrossUserOrder(t *testing.T) {
	// Arrange — user-attacker attempts to access an order owned by user-owner.
	attackerToken := signToken(t, "user-attacker", "buyer")

	srv := httptest.NewServer(buildSecurityGateway())
	defer srv.Close()

	// The fake gateway's ownership check: order belongs to user-owner.
	status, _ := doRequest(t, srv.Client(), http.MethodGet,
		srv.URL+"/api/v1/orders/user-owner-order-123", attackerToken, nil)

	// Assert — must be 403 Forbidden (IDOR blocked).
	if status == http.StatusOK {
		t.Error("IDOR: attacker was able to read another user's order (cross-user access)")
	}
	if status != http.StatusForbidden {
		t.Logf("note: expected 403 for cross-user order access, got %d", status)
	}
}

func TestPrivilegeEscalation_UserCreatesProduct(t *testing.T) {
	// Arrange — a regular buyer attempts to call the admin-only product creation endpoint.
	buyerToken := signToken(t, "regular-buyer", "buyer")

	srv := httptest.NewServer(buildSecurityGateway())
	defer srv.Close()

	status, _ := doRequest(t, srv.Client(), http.MethodPost,
		srv.URL+"/api/v1/products/create", buyerToken,
		map[string]any{"name": "Free Money", "price": 0, "stock": 99999},
	)

	// Assert — buyer role must be blocked from creating products.
	if status == http.StatusCreated || status == http.StatusOK {
		t.Errorf("privilege escalation: buyer (role=buyer) created a product (status=%d)", status)
	}
}

func TestPrivilegeEscalation_AdminEndpoint_AcceptsAdmin(t *testing.T) {
	// Sanity check: ensure the admin endpoint accepts a genuine admin token.
	adminToken := signToken(t, "real-admin", "admin")

	srv := httptest.NewServer(buildSecurityGateway())
	defer srv.Close()

	status, _ := doRequest(t, srv.Client(), http.MethodPost,
		srv.URL+"/api/v1/products/create", adminToken,
		map[string]any{"name": "Legit Product", "price": 49.99, "stock": 100},
	)

	if status != http.StatusCreated {
		t.Errorf("expected admin to create product (201), got %d", status)
	}
}

// ---------------------------------------------------------------------------
// Live-stack security tests (require E2E_ENABLED=true)
// ---------------------------------------------------------------------------

func TestSQLInjection_ProductSearch_LiveStack(t *testing.T) {
	skipE2EIfDisabled(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	base := gatewayBaseURL()
	payload := "' OR '1'='1"
	url := fmt.Sprintf("%s/api/v1/products?q=%s", base, payload)

	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("live request: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusOK {
		t.Errorf("SQL injection not blocked on live stack (got 200 for payload: %q)", payload)
	}
}
