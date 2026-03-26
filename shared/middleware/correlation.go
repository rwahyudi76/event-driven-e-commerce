package middleware

import (
	"context"
	"net/http"

	"github.com/google/uuid"
)

const (
	// CorrelationIDHeader is the canonical header name for distributed tracing.
	CorrelationIDHeader = "X-Correlation-ID"

	contextKeyCorrelationID contextKey = "correlation_id"
)

// CorrelationID is an HTTP middleware that reads the X-Correlation-ID request
// header. If the header is absent or empty, a new UUID is generated. The value
// is stored in the request context and echoed back in the response header.
func CorrelationID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(CorrelationIDHeader)
		if id == "" {
			id = uuid.NewString()
		}

		// Store in context so downstream code can use CorrelationIDFromContext.
		ctx := context.WithValue(r.Context(), contextKeyCorrelationID, id)

		// Echo back to the caller so they can correlate their own logs.
		w.Header().Set(CorrelationIDHeader, id)

		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// CorrelationIDFromContext retrieves the correlation ID from the given context.
// Returns an empty string if not set.
func CorrelationIDFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(contextKeyCorrelationID).(string); ok {
		return v
	}
	return ""
}
