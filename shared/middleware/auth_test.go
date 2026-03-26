package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const testSecret = "test-super-secret-key-32-bytes!!"

// makeToken creates a signed JWT with the given claims. expires controls
// whether the token has already expired.
func makeToken(t *testing.T, userID, email, role string, expires time.Duration) string {
	t.Helper()
	claims := &Claims{
		UserID: userID,
		Email:  email,
		Role:   role,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(expires)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString([]byte(testSecret))
	if err != nil {
		t.Fatalf("makeToken: %v", err)
	}
	return signed
}

// okHandler is a trivial next-handler that always returns 200.
var okHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
})

func TestJWT_ValidToken_Passes(t *testing.T) {
	// Arrange
	token := makeToken(t, "user-42", "alice@example.com", "buyer", time.Hour)
	mw := AuthMiddleware(testSecret)
	handler := mw(okHandler)

	req := httptest.NewRequest(http.MethodGet, "/orders", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	// Act
	handler.ServeHTTP(rec, req)

	// Assert
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", rec.Code)
	}
}

func TestJWT_ExpiredToken_401(t *testing.T) {
	// Arrange — token expired 1 hour ago
	token := makeToken(t, "user-42", "alice@example.com", "buyer", -time.Hour)
	mw := AuthMiddleware(testSecret)
	handler := mw(okHandler)

	req := httptest.NewRequest(http.MethodGet, "/orders", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	// Act
	handler.ServeHTTP(rec, req)

	// Assert
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 for expired token, got %d", rec.Code)
	}
}

func TestJWT_WrongSecret_401(t *testing.T) {
	// Arrange — sign with a different secret
	claims := &Claims{
		UserID: "user-1",
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, _ := token.SignedString([]byte("wrong-secret"))

	mw := AuthMiddleware(testSecret)
	handler := mw(okHandler)

	req := httptest.NewRequest(http.MethodGet, "/orders", nil)
	req.Header.Set("Authorization", "Bearer "+signed)
	rec := httptest.NewRecorder()

	// Act
	handler.ServeHTTP(rec, req)

	// Assert
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 for wrong secret, got %d", rec.Code)
	}
}

func TestJWT_MissingHeader_401(t *testing.T) {
	// Arrange — no Authorization header
	mw := AuthMiddleware(testSecret)
	handler := mw(okHandler)

	req := httptest.NewRequest(http.MethodGet, "/orders", nil)
	rec := httptest.NewRecorder()

	// Act
	handler.ServeHTTP(rec, req)

	// Assert
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 for missing header, got %d", rec.Code)
	}
}

func TestJWT_MalformedToken_401(t *testing.T) {
	// Arrange — header present but token is garbage
	mw := AuthMiddleware(testSecret)
	handler := mw(okHandler)

	req := httptest.NewRequest(http.MethodGet, "/orders", nil)
	req.Header.Set("Authorization", "Bearer not.a.real.jwt")
	rec := httptest.NewRecorder()

	// Act
	handler.ServeHTTP(rec, req)

	// Assert
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 for malformed token, got %d", rec.Code)
	}
}

func TestJWT_RoleExtraction(t *testing.T) {
	// Arrange — valid token carrying role=admin
	token := makeToken(t, "user-99", "bob@example.com", "admin", time.Hour)
	mw := AuthMiddleware(testSecret)

	var gotRole string
	capture := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotRole = RoleFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	})

	handler := mw(capture)
	req := httptest.NewRequest(http.MethodGet, "/admin", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	// Act
	handler.ServeHTTP(rec, req)

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if gotRole != "admin" {
		t.Errorf("expected role=admin in context, got %q", gotRole)
	}
}

func TestJWT_PublicPath_Bypasses(t *testing.T) {
	// Arrange — no token but /health is public
	mw := AuthMiddleware(testSecret, "/health")
	handler := mw(okHandler)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()

	// Act
	handler.ServeHTTP(rec, req)

	// Assert
	if rec.Code != http.StatusOK {
		t.Errorf("expected public path to bypass auth, got %d", rec.Code)
	}
}
