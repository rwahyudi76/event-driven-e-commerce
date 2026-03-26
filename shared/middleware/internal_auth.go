package middleware

import (
	"context"
	"crypto/subtle"
	"net/http"
)

const (
	// ServiceKeyHeader is the header name carrying the shared service secret.
	ServiceKeyHeader = "X-Service-Key"
	// ServiceNameHeader identifies which service is making the call.
	ServiceNameHeader = "X-Service-Name"

	contextKeyServiceName contextKey = "service_name"
)

// InternalAuthMiddleware returns an HTTP middleware that validates service-to-
// service calls using a pre-shared key.
//
// Behaviour:
//   - Request carries NO X-Service-Key  → pass through (external user request;
//     JWT middleware handles auth separately).
//   - Request carries a VALID key       → inject service name into context.
//   - Request carries an INVALID key    → 403 Forbidden.
//
// Usage:
//
//	r.Use(middleware.InternalAuthMiddleware(cfg.ServiceKey))
func InternalAuthMiddleware(sharedSecret string) func(http.Handler) http.Handler {
	secretBytes := []byte(sharedSecret)

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			key := r.Header.Get(ServiceKeyHeader)

			// No service key — external request, let JWT auth handle it downstream.
			if key == "" {
				next.ServeHTTP(w, r)
				return
			}

			// Constant-time comparison prevents timing-oracle attacks.
			if subtle.ConstantTimeCompare([]byte(key), secretBytes) != 1 {
				http.Error(w, `{"error":"invalid service key"}`, http.StatusForbidden)
				return
			}

			name := r.Header.Get(ServiceNameHeader)
			if name == "" {
				name = "unknown-service"
			}

			ctx := context.WithValue(r.Context(), contextKeyServiceName, name)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// RequireInternalAuth is a stricter variant that rejects any request that does
// NOT supply a valid X-Service-Key header. Use on endpoints that must only be
// reachable by peer services (e.g. saga callbacks, internal admin routes).
func RequireInternalAuth(sharedSecret string) func(http.Handler) http.Handler {
	secretBytes := []byte(sharedSecret)

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			key := r.Header.Get(ServiceKeyHeader)
			if key == "" {
				http.Error(w, `{"error":"service key required"}`, http.StatusUnauthorized)
				return
			}

			if subtle.ConstantTimeCompare([]byte(key), secretBytes) != 1 {
				http.Error(w, `{"error":"invalid service key"}`, http.StatusForbidden)
				return
			}

			name := r.Header.Get(ServiceNameHeader)
			if name == "" {
				name = "unknown-service"
			}

			ctx := context.WithValue(r.Context(), contextKeyServiceName, name)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// CallerServiceFromContext retrieves the authenticated service name injected by
// InternalAuthMiddleware or RequireInternalAuth.
// Returns an empty string for external (non-service) requests.
func CallerServiceFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(contextKeyServiceName).(string); ok {
		return v
	}
	return ""
}
