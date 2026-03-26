package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

const testServiceKey = "super-secret-internal-key-abc123"

// buildInternalHandler wraps InternalAuthMiddleware around a trivial 200-OK handler.
func buildInternalHandler(secret string) http.Handler {
	return InternalAuthMiddleware(secret)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
}

func TestInternalAuth_ValidKey(t *testing.T) {
	// Arrange — request carries the correct X-Service-Key
	handler := buildInternalHandler(testServiceKey)
	var callerName string
	capture := InternalAuthMiddleware(testServiceKey)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callerName = CallerServiceFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodPost, "/internal/saga/callback", nil)
	req.Header.Set(ServiceKeyHeader, testServiceKey)
	req.Header.Set(ServiceNameHeader, "payment-service")
	rec := httptest.NewRecorder()

	// Act
	capture.ServeHTTP(rec, req)

	// Assert
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 for valid service key, got %d", rec.Code)
	}
	if callerName != "payment-service" {
		t.Errorf("expected caller name 'payment-service' in context, got %q", callerName)
	}
	_ = handler // avoid unused warning
}

func TestInternalAuth_WrongKey_403(t *testing.T) {
	// Arrange — request carries an incorrect key
	handler := buildInternalHandler(testServiceKey)

	req := httptest.NewRequest(http.MethodPost, "/internal/saga/callback", nil)
	req.Header.Set(ServiceKeyHeader, "wrong-key")
	rec := httptest.NewRecorder()

	// Act
	handler.ServeHTTP(rec, req)

	// Assert
	if rec.Code != http.StatusForbidden {
		t.Errorf("expected 403 for wrong service key, got %d", rec.Code)
	}
}

func TestInternalAuth_NoKey_PassesThrough(t *testing.T) {
	// Arrange — no X-Service-Key header; middleware should pass through to next
	// (external user request — JWT middleware handles auth separately).
	var reached bool
	handler := InternalAuthMiddleware(testServiceKey)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/orders", nil)
	// No ServiceKeyHeader set.
	rec := httptest.NewRecorder()

	// Act
	handler.ServeHTTP(rec, req)

	// Assert — next handler must be called (external request, not blocked)
	if !reached {
		t.Error("expected next handler to be reached when no X-Service-Key is present")
	}
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 (pass-through), got %d", rec.Code)
	}
}

func TestRequireInternalAuth_NoKey_403(t *testing.T) {
	// Arrange — RequireInternalAuth blocks ALL requests missing the key
	handler := RequireInternalAuth(testServiceKey)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodPost, "/internal/admin", nil)
	// No ServiceKeyHeader set.
	rec := httptest.NewRecorder()

	// Act
	handler.ServeHTTP(rec, req)

	// Assert
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 for missing key on RequireInternalAuth endpoint, got %d", rec.Code)
	}
}

func TestRequireInternalAuth_ValidKey_200(t *testing.T) {
	// Arrange — correct key on a RequireInternalAuth-guarded endpoint
	handler := RequireInternalAuth(testServiceKey)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodPost, "/internal/admin", nil)
	req.Header.Set(ServiceKeyHeader, testServiceKey)
	rec := httptest.NewRecorder()

	// Act
	handler.ServeHTTP(rec, req)

	// Assert
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 for valid key on RequireInternalAuth, got %d", rec.Code)
	}
}
