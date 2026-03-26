package handlers_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
	"go.uber.org/zap"

	"gitlab.com/w11ga/event-driven-ecommerce/user/internal/handlers"
	"gitlab.com/w11ga/event-driven-ecommerce/user/internal/models"
	"gitlab.com/w11ga/event-driven-ecommerce/user/internal/repository"
)

// ---------------------------------------------------------------------------
// Mock repository
// ---------------------------------------------------------------------------

type mockUserRepo struct {
	users         map[string]*models.User // email → user
	byID          map[string]*models.User // id    → user
	refreshTokens map[string]string       // tokenHash → userID
	revokedHashes map[string]bool
	createErr     error
}

func newMockUserRepo() *mockUserRepo {
	return &mockUserRepo{
		users:         make(map[string]*models.User),
		byID:          make(map[string]*models.User),
		refreshTokens: make(map[string]string),
		revokedHashes: make(map[string]bool),
	}
}

func (m *mockUserRepo) Create(_ context.Context, email, passwordHash, name string, role models.Role) (*models.User, error) {
	if m.createErr != nil {
		return nil, m.createErr
	}
	if _, exists := m.users[email]; exists {
		return nil, repository.ErrEmailTaken
	}
	u := &models.User{
		ID:           "user-" + email,
		Email:        email,
		PasswordHash: passwordHash,
		Name:         name,
		Role:         role,
		IsActive:     true,
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}
	m.users[email] = u
	m.byID[u.ID] = u
	return u, nil
}

func (m *mockUserRepo) FindByEmail(_ context.Context, email string) (*models.User, error) {
	u, ok := m.users[email]
	if !ok {
		return nil, repository.ErrUserNotFound
	}
	return u, nil
}

func (m *mockUserRepo) FindByID(_ context.Context, id string) (*models.User, error) {
	u, ok := m.byID[id]
	if !ok {
		return nil, repository.ErrUserNotFound
	}
	return u, nil
}

func (m *mockUserRepo) Update(_ context.Context, id, name, email string) (*models.User, error) {
	u, ok := m.byID[id]
	if !ok {
		return nil, repository.ErrUserNotFound
	}
	u.Name = name
	u.Email = email
	return u, nil
}

func (m *mockUserRepo) StoreRefreshToken(_ context.Context, userID, tokenHash string, _ time.Time) error {
	m.refreshTokens[tokenHash] = userID
	return nil
}

func (m *mockUserRepo) FindRefreshToken(_ context.Context, tokenHash string) (string, error) {
	if m.revokedHashes[tokenHash] {
		return "", repository.ErrUserNotFound
	}
	uid, ok := m.refreshTokens[tokenHash]
	if !ok {
		return "", repository.ErrUserNotFound
	}
	return uid, nil
}

func (m *mockUserRepo) RevokeRefreshToken(_ context.Context, tokenHash string) error {
	m.revokedHashes[tokenHash] = true
	delete(m.refreshTokens, tokenHash)
	return nil
}

func (m *mockUserRepo) RevokeAllUserTokens(_ context.Context, _ string) error {
	m.refreshTokens = make(map[string]string)
	m.revokedHashes = make(map[string]bool)
	return nil
}

// ---------------------------------------------------------------------------
// Mock session store
// ---------------------------------------------------------------------------

type mockSessionStore struct {
	blacklisted map[string]bool
	sessions    map[string][]string // userID → []tokenHash
}

func newMockSessionStore() *mockSessionStore {
	return &mockSessionStore{
		blacklisted: make(map[string]bool),
		sessions:    make(map[string][]string),
	}
}

func (s *mockSessionStore) Store(_ context.Context, userID, tokenHash string, _ time.Duration) error {
	s.sessions[userID] = append(s.sessions[userID], tokenHash)
	return nil
}

func (s *mockSessionStore) Blacklist(_ context.Context, tokenHash string, _ time.Duration) error {
	s.blacklisted[tokenHash] = true
	return nil
}

func (s *mockSessionStore) IsBlacklisted(_ context.Context, tokenHash string) bool {
	return s.blacklisted[tokenHash]
}

func (s *mockSessionStore) DeleteAllSessions(_ context.Context, userID string) error {
	delete(s.sessions, userID)
	return nil
}

func (s *mockSessionStore) ActiveSessionCount(_ context.Context, userID string) (int64, error) {
	return int64(len(s.sessions[userID])), nil
}

// ---------------------------------------------------------------------------
// Test helpers
// ---------------------------------------------------------------------------

// sha256Hex replicates the hashToken function used internally by the handler.
// Refresh tokens are stored and compared only by their SHA-256 hex digest.
func sha256Hex(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// buildHandler wires an AuthHandler with mock dependencies and returns a mux.
func buildHandler(t *testing.T) (http.Handler, *mockUserRepo, *mockSessionStore) {
	t.Helper()
	repo := newMockUserRepo()
	sess := newMockSessionStore()
	h := handlers.NewAuthHandler(repo, sess, "test-secret-32byteslong12345678", zap.NewNop())

	mux := http.NewServeMux()
	mux.HandleFunc("/register", h.Register)
	mux.HandleFunc("/login", h.Login)
	mux.HandleFunc("/refresh", h.Refresh)
	mux.HandleFunc("/logout", h.Logout)
	return mux, repo, sess
}

func doRequest(t *testing.T, h http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func decodeBody(t *testing.T, w *httptest.ResponseRecorder, dst any) {
	t.Helper()
	if err := json.NewDecoder(w.Body).Decode(dst); err != nil {
		t.Fatalf("decode response body: %v", err)
	}
}

func registerUser(t *testing.T, h http.Handler, email, password, name string) models.AuthResponse {
	t.Helper()
	w := doRequest(t, h, http.MethodPost, "/register", map[string]string{
		"email": email, "password": password, "name": name,
	})
	if w.Code != http.StatusCreated {
		t.Fatalf("register failed with %d: %s", w.Code, w.Body.String())
	}
	var resp models.AuthResponse
	decodeBody(t, w, &resp)
	return resp
}

// ---------------------------------------------------------------------------
// Register
// ---------------------------------------------------------------------------

func TestRegister_Success(t *testing.T) {
	// Arrange
	mux, _, _ := buildHandler(t)

	// Act
	w := doRequest(t, mux, http.MethodPost, "/register", map[string]string{
		"email":    "alice@example.com",
		"password": "securepass",
		"name":     "Alice",
	})

	// Assert
	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d — body: %s", w.Code, w.Body.String())
	}
	var resp models.AuthResponse
	decodeBody(t, w, &resp)
	if resp.AccessToken == "" {
		t.Error("expected non-empty access_token")
	}
	if resp.RefreshToken == "" {
		t.Error("expected non-empty refresh_token")
	}
	if resp.TokenType != "Bearer" {
		t.Errorf("expected token_type=Bearer, got %q", resp.TokenType)
	}
}

func TestRegister_DuplicateEmail(t *testing.T) {
	// Arrange
	mux, _, _ := buildHandler(t)
	payload := map[string]string{
		"email": "dup@example.com", "password": "securepass", "name": "Dup",
	}
	doRequest(t, mux, http.MethodPost, "/register", payload)

	// Act — second registration with identical email
	w := doRequest(t, mux, http.MethodPost, "/register", payload)

	// Assert
	if w.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d — body: %s", w.Code, w.Body.String())
	}
}

func TestRegister_EmptyFields(t *testing.T) {
	// Arrange
	mux, _, _ := buildHandler(t)

	// Act — all required fields blank
	w := doRequest(t, mux, http.MethodPost, "/register", map[string]string{
		"email": "", "password": "", "name": "",
	})

	// Assert
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestRegister_WeakPassword(t *testing.T) {
	// Arrange
	mux, _, _ := buildHandler(t)

	// Act — password shorter than 8 characters
	w := doRequest(t, mux, http.MethodPost, "/register", map[string]string{
		"email": "weak@example.com", "password": "short", "name": "Weak",
	})

	// Assert
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d — body: %s", w.Code, w.Body.String())
	}
}

// ---------------------------------------------------------------------------
// Login
// ---------------------------------------------------------------------------

func TestLogin_Success(t *testing.T) {
	// Arrange
	mux, repo, _ := buildHandler(t)
	hash, _ := bcrypt.GenerateFromPassword([]byte("mypassword"), bcrypt.MinCost)
	u := &models.User{
		ID: "u1", Email: "login@example.com",
		PasswordHash: string(hash), Name: "Login User",
		Role: models.RoleCustomer, IsActive: true,
	}
	repo.users["login@example.com"] = u
	repo.byID["u1"] = u

	// Act
	w := doRequest(t, mux, http.MethodPost, "/login", map[string]string{
		"email": "login@example.com", "password": "mypassword",
	})

	// Assert
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d — body: %s", w.Code, w.Body.String())
	}
	var resp models.AuthResponse
	decodeBody(t, w, &resp)
	if resp.AccessToken == "" {
		t.Error("expected non-empty access_token")
	}
}

func TestLogin_WrongPassword(t *testing.T) {
	// Arrange
	mux, repo, _ := buildHandler(t)
	hash, _ := bcrypt.GenerateFromPassword([]byte("correct"), bcrypt.MinCost)
	u := &models.User{
		ID: "u2", Email: "bob@example.com",
		PasswordHash: string(hash), Name: "Bob",
		Role: models.RoleCustomer, IsActive: true,
	}
	repo.users["bob@example.com"] = u
	repo.byID["u2"] = u

	// Act
	w := doRequest(t, mux, http.MethodPost, "/login", map[string]string{
		"email": "bob@example.com", "password": "wrong",
	})

	// Assert
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", w.Code)
	}
}

func TestLogin_UnknownEmail(t *testing.T) {
	// Arrange
	mux, _, _ := buildHandler(t)

	// Act
	w := doRequest(t, mux, http.MethodPost, "/login", map[string]string{
		"email": "nobody@example.com", "password": "anything",
	})

	// Assert
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", w.Code)
	}
}

// ---------------------------------------------------------------------------
// Refresh
// ---------------------------------------------------------------------------

func TestRefresh_Valid(t *testing.T) {
	// Arrange — register to obtain a valid refresh token
	mux, _, _ := buildHandler(t)
	auth := registerUser(t, mux, "refresh@example.com", "password123", "RefreshUser")

	// Act
	w := doRequest(t, mux, http.MethodPost, "/refresh", map[string]string{
		"refresh_token": auth.RefreshToken,
	})

	// Assert
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d — body: %s", w.Code, w.Body.String())
	}
	var resp models.RefreshResponse
	decodeBody(t, w, &resp)
	if resp.AccessToken == "" {
		t.Error("expected new access_token after refresh")
	}
	if resp.RefreshToken == "" {
		t.Error("expected new refresh_token after rotation")
	}
}

func TestRefresh_Expired(t *testing.T) {
	// Arrange — no valid token exists
	mux, _, _ := buildHandler(t)

	// Act
	w := doRequest(t, mux, http.MethodPost, "/refresh", map[string]string{
		"refresh_token": "this-token-was-never-issued",
	})

	// Assert
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", w.Code)
	}
}

func TestRefresh_Blacklisted(t *testing.T) {
	// Arrange — register, then blacklist the returned refresh token hash
	mux, _, sess := buildHandler(t)
	auth := registerUser(t, mux, "blacklist@example.com", "password123", "BlacklistUser")

	// The handler stores the SHA-256 hash of the raw token; replicate that.
	tokenHash := sha256Hex(auth.RefreshToken)
	sess.blacklisted[tokenHash] = true

	// Act
	w := doRequest(t, mux, http.MethodPost, "/refresh", map[string]string{
		"refresh_token": auth.RefreshToken,
	})

	// Assert
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d — body: %s", w.Code, w.Body.String())
	}
}

// ---------------------------------------------------------------------------
// Logout
// ---------------------------------------------------------------------------

func TestLogout_Success(t *testing.T) {
	// Arrange
	mux, _, _ := buildHandler(t)
	auth := registerUser(t, mux, "logout@example.com", "password123", "LogoutUser")

	// Act — revoke just the one refresh token
	w := doRequest(t, mux, http.MethodPost, "/logout", map[string]string{
		"refresh_token": auth.RefreshToken,
	})

	// Assert
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	// The revoked token must no longer be usable for refresh.
	w2 := doRequest(t, mux, http.MethodPost, "/refresh", map[string]string{
		"refresh_token": auth.RefreshToken,
	})
	if w2.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after logout, got %d", w2.Code)
	}
}

func TestLogout_AllSessions(t *testing.T) {
	// Arrange — register twice to accumulate two refresh tokens
	mux, repo, sess := buildHandler(t)
	auth1 := registerUser(t, mux, "all1@example.com", "password123", "All1")
	_ = auth1

	// Manually add a second session for the same user.
	uid := repo.byID["user-all1@example.com"].ID
	sess.sessions[uid] = append(sess.sessions[uid], "extra-hash")

	// Act — logout without specifying a token → revoke all
	w := doRequest(t, mux, http.MethodPost, "/logout", map[string]string{})

	// Assert
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	// All sessions for this user have been cleared.
	count, _ := sess.ActiveSessionCount(context.Background(), uid)
	if count != 0 {
		t.Errorf("expected 0 active sessions after logout-all, got %d", count)
	}
}
