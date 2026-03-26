package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// buildCORSHandler is a test helper that wires CORS middleware in front of a
// trivial 200-OK handler.
func buildCORSHandler(cfg CORSConfig) http.Handler {
	return CORS(cfg)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
}

func TestCORS_AllowedOrigin(t *testing.T) {
	// Arrange — explicit allow-list containing the request origin
	cfg := CORSConfig{
		AllowedOrigins: []string{"https://shop.example.com"},
		AllowedMethods: []string{"GET", "POST"},
		AllowedHeaders: []string{"Content-Type", "Authorization"},
	}
	handler := buildCORSHandler(cfg)

	req := httptest.NewRequest(http.MethodGet, "/products", nil)
	req.Header.Set("Origin", "https://shop.example.com")
	rec := httptest.NewRecorder()

	// Act
	handler.ServeHTTP(rec, req)

	// Assert
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", rec.Code)
	}
	got := rec.Header().Get("Access-Control-Allow-Origin")
	if got != "https://shop.example.com" {
		t.Errorf("expected ACAO=https://shop.example.com, got %q", got)
	}
}

func TestCORS_DisallowedOrigin(t *testing.T) {
	// Arrange — origin not in the allow-list
	cfg := CORSConfig{
		AllowedOrigins: []string{"https://shop.example.com"},
		AllowedMethods: []string{"GET"},
		AllowedHeaders: []string{"Content-Type"},
	}
	handler := buildCORSHandler(cfg)

	req := httptest.NewRequest(http.MethodGet, "/products", nil)
	req.Header.Set("Origin", "https://evil.com")
	rec := httptest.NewRecorder()

	// Act
	handler.ServeHTTP(rec, req)

	// Assert — ACAO header must not be set for disallowed origin
	got := rec.Header().Get("Access-Control-Allow-Origin")
	if got != "" {
		t.Errorf("expected no ACAO header for disallowed origin, got %q", got)
	}
	// The request itself still passes through (CORS is a browser contract).
	if rec.Code != http.StatusOK {
		t.Errorf("expected underlying handler 200, got %d", rec.Code)
	}
}

func TestCORS_Preflight_OPTIONS(t *testing.T) {
	// Arrange — OPTIONS preflight from an allowed origin
	cfg := DefaultCORSConfig()
	handler := buildCORSHandler(cfg)

	req := httptest.NewRequest(http.MethodOptions, "/orders", nil)
	req.Header.Set("Origin", "https://app.example.com")
	req.Header.Set("Access-Control-Request-Method", "POST")
	req.Header.Set("Access-Control-Request-Headers", "Content-Type, Authorization")
	rec := httptest.NewRecorder()

	// Act
	handler.ServeHTTP(rec, req)

	// Assert — preflight must return 204 No Content and not call next handler
	if rec.Code != http.StatusNoContent {
		t.Errorf("expected 204 for preflight OPTIONS, got %d", rec.Code)
	}
	// Methods header must be present
	methods := rec.Header().Get("Access-Control-Allow-Methods")
	if methods == "" {
		t.Error("expected Access-Control-Allow-Methods to be set on preflight")
	}
}

func TestCORS_Wildcard_AllowsAnyOrigin(t *testing.T) {
	// Arrange — wildcard config (default dev config)
	cfg := DefaultCORSConfig() // AllowedOrigins: ["*"]
	handler := buildCORSHandler(cfg)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Origin", "https://any-origin.io")
	rec := httptest.NewRecorder()

	// Act
	handler.ServeHTTP(rec, req)

	// Assert — wildcard config returns "*" in ACAO
	got := rec.Header().Get("Access-Control-Allow-Origin")
	if got != "*" {
		t.Errorf("expected ACAO=* for wildcard config, got %q", got)
	}
}
