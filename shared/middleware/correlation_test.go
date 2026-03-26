package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCorrelation_Generates_WhenMissing(t *testing.T) {
	// Arrange — no X-Correlation-ID on the incoming request
	var capturedID string
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedID = CorrelationIDFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	})

	handler := CorrelationID(next)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	// Act
	handler.ServeHTTP(rec, req)

	// Assert — a non-empty UUID must have been generated
	if capturedID == "" {
		t.Error("expected a generated correlation ID in context, got empty string")
	}
}

func TestCorrelation_PassesThrough_WhenPresent(t *testing.T) {
	// Arrange — caller supplies a correlation ID
	const existingID = "req-12345-abcde"
	var capturedID string
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedID = CorrelationIDFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	})

	handler := CorrelationID(next)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(CorrelationIDHeader, existingID)
	rec := httptest.NewRecorder()

	// Act
	handler.ServeHTTP(rec, req)

	// Assert — the supplied ID must pass through unchanged
	if capturedID != existingID {
		t.Errorf("expected correlation ID %q in context, got %q", existingID, capturedID)
	}
}

func TestCorrelation_InResponseHeader(t *testing.T) {
	// Arrange — check that the ID is echoed back in the response
	const suppliedID = "my-trace-id-999"
	handler := CorrelationID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(CorrelationIDHeader, suppliedID)
	rec := httptest.NewRecorder()

	// Act
	handler.ServeHTTP(rec, req)

	// Assert — response must echo the same header
	got := rec.Header().Get(CorrelationIDHeader)
	if got != suppliedID {
		t.Errorf("expected response header %s=%q, got %q", CorrelationIDHeader, suppliedID, got)
	}
}

func TestCorrelation_GeneratedID_AppearsInResponseHeader(t *testing.T) {
	// Arrange — no incoming header; generated ID must still be in response
	handler := CorrelationID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	// Act
	handler.ServeHTTP(rec, req)

	// Assert
	got := rec.Header().Get(CorrelationIDHeader)
	if got == "" {
		t.Error("expected a generated correlation ID in response header, got empty string")
	}
}
