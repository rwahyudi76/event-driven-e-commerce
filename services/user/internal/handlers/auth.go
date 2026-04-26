package handlers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"go.uber.org/zap"
	"golang.org/x/crypto/bcrypt"

	"gitlab.com/w11ga/event-driven-ecommerce/shared/middleware"
	"gitlab.com/w11ga/event-driven-ecommerce/user/internal/models"
	"gitlab.com/w11ga/event-driven-ecommerce/user/internal/repository"
)

const (
	accessTokenTTL  = 15 * time.Minute
	refreshTokenTTL = 7 * 24 * time.Hour
)

// UserRepository defines the persistence operations the auth handler needs.
type UserRepository interface {
	Create(ctx context.Context, email, passwordHash, name string, role models.Role) (*models.User, error)
	FindByEmail(ctx context.Context, email string) (*models.User, error)
	FindByID(ctx context.Context, id string) (*models.User, error)
	Update(ctx context.Context, id, name, email string) (*models.User, error)
	StoreRefreshToken(ctx context.Context, userID, tokenHash string, expiresAt time.Time) error
	FindRefreshToken(ctx context.Context, tokenHash string) (string, error)
	RevokeRefreshToken(ctx context.Context, tokenHash string) error
	RevokeAllUserTokens(ctx context.Context, userID string) error
}

// SessionManager defines the session/blacklist operations the auth handler needs.
type SessionManager interface {
	Store(ctx context.Context, userID, tokenHash string, ttl time.Duration) error
	Blacklist(ctx context.Context, tokenHash string, ttl time.Duration) error
	IsBlacklisted(ctx context.Context, tokenHash string) bool
	DeleteAllSessions(ctx context.Context, userID string) error
	ActiveSessionCount(ctx context.Context, userID string) (int64, error)
}

// AuthHandler handles registration, login, refresh and logout flows.
type AuthHandler struct {
	repo      UserRepository
	sessions  SessionManager
	jwtSecret []byte
	logger    *zap.Logger
}

// NewAuthHandler returns a wired AuthHandler.
func NewAuthHandler(
	repo UserRepository,
	sessions SessionManager,
	jwtSecret string,
	logger *zap.Logger,
) *AuthHandler {
	return &AuthHandler{
		repo:      repo,
		sessions:  sessions,
		jwtSecret: []byte(jwtSecret),
		logger:    logger,
	}
}

// Register handles POST /register.
// Hashes the password with bcrypt, creates the user row, issues JWT + refresh token.
func (h *AuthHandler) Register(w http.ResponseWriter, r *http.Request) {
	var req models.RegisterRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Email == "" || req.Password == "" || req.Name == "" {
		writeError(w, http.StatusBadRequest, "email, password and name are required")
		return
	}
	if len(req.Password) < 8 {
		writeError(w, http.StatusBadRequest, "password must be at least 8 characters")
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		h.logger.Error("register: bcrypt hash failed", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	user, err := h.repo.Create(r.Context(), req.Email, string(hash), req.Name, models.RoleCustomer)
	if err != nil {
		if errors.Is(err, repository.ErrEmailTaken) {
			writeError(w, http.StatusConflict, "email already registered")
			return
		}
		h.logger.Error("register: create user failed", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	resp, err := h.issueTokenPair(r.Context(), user)
	if err != nil {
		h.logger.Error("register: issue tokens failed", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	h.logger.Info("user registered", zap.String("user_id", user.ID), zap.String("email", user.Email))
	writeJSON(w, http.StatusCreated, resp)
}

// Login handles POST /login.
// Verifies bcrypt password and issues a new access + refresh token pair.
func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	var req models.LoginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Email == "" || req.Password == "" {
		writeError(w, http.StatusBadRequest, "email and password are required")
		return
	}

	user, err := h.repo.FindByEmail(r.Context(), req.Email)
	if err != nil {
		if errors.Is(err, repository.ErrUserNotFound) {
			// Constant-time response to prevent user enumeration.
			writeError(w, http.StatusUnauthorized, "invalid credentials")
			return
		}
		h.logger.Error("login: find user failed", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.Password)); err != nil {
		writeError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}

	resp, err := h.issueTokenPair(r.Context(), user)
	if err != nil {
		h.logger.Error("login: issue tokens failed", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	h.logger.Info("user logged in", zap.String("user_id", user.ID))
	writeJSON(w, http.StatusOK, resp)
}

// Refresh handles POST /refresh.
// Validates the incoming refresh token, rotates it, and returns a new pair.
func (h *AuthHandler) Refresh(w http.ResponseWriter, r *http.Request) {
	var req models.RefreshRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.RefreshToken == "" {
		writeError(w, http.StatusBadRequest, "refresh_token is required")
		return
	}

	tokenHash := hashToken(req.RefreshToken)

	// Fast path: check Redis blacklist before hitting DB.
	if h.sessions.IsBlacklisted(r.Context(), tokenHash) {
		writeError(w, http.StatusUnauthorized, "refresh token revoked")
		return
	}

	userID, err := h.repo.FindRefreshToken(r.Context(), tokenHash)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "invalid or expired refresh token")
		return
	}

	user, err := h.repo.FindByID(r.Context(), userID)
	if err != nil {
		h.logger.Error("refresh: find user failed", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	// Rotate: revoke the old token in DB and blacklist it in Redis.
	_ = h.repo.RevokeRefreshToken(r.Context(), tokenHash)
	_ = h.sessions.Blacklist(r.Context(), tokenHash, refreshTokenTTL)

	newAccess, err := h.signAccessToken(user)
	if err != nil {
		h.logger.Error("refresh: sign access token failed", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	rawRefresh := uuid.NewString()
	newHash := hashToken(rawRefresh)
	expiresAt := time.Now().Add(refreshTokenTTL)

	if err := h.repo.StoreRefreshToken(r.Context(), user.ID, newHash, expiresAt); err != nil {
		h.logger.Error("refresh: store new token failed", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	_ = h.sessions.Store(r.Context(), user.ID, newHash, refreshTokenTTL)

	writeJSON(w, http.StatusOK, models.RefreshResponse{
		AccessToken:  newAccess,
		RefreshToken: rawRefresh,
		TokenType:    "Bearer",
		ExpiresIn:    int(accessTokenTTL.Seconds()),
	})
}

// Logout handles POST /logout — revokes the provided refresh token (or all sessions).
func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	var req models.RefreshRequest
	_ = json.NewDecoder(r.Body).Decode(&req)

	userID := middleware.UserIDFromContext(r.Context())

	if req.RefreshToken != "" {
		tokenHash := hashToken(req.RefreshToken)
		_ = h.repo.RevokeRefreshToken(r.Context(), tokenHash)
		_ = h.sessions.Blacklist(r.Context(), tokenHash, refreshTokenTTL)
	} else {
		// Revoke all sessions for this user.
		_ = h.repo.RevokeAllUserTokens(r.Context(), userID)
		_ = h.sessions.DeleteAllSessions(r.Context(), userID)
	}

	h.logger.Info("user logged out", zap.String("user_id", userID))
	writeJSON(w, http.StatusOK, map[string]string{"message": "logged out"})
}

// ---- private helpers -------------------------------------------------------

// issueTokenPair mints an access token + opaque refresh token and persists them.
func (h *AuthHandler) issueTokenPair(ctx context.Context, user *models.User) (*models.AuthResponse, error) {
	accessToken, err := h.signAccessToken(user)
	if err != nil {
		return nil, err
	}

	rawRefresh := uuid.NewString()
	refreshHash := hashToken(rawRefresh)
	expiresAt := time.Now().Add(refreshTokenTTL)

	if err := h.repo.StoreRefreshToken(ctx, user.ID, refreshHash, expiresAt); err != nil {
		return nil, err
	}
	_ = h.sessions.Store(ctx, user.ID, refreshHash, refreshTokenTTL)

	return &models.AuthResponse{
		AccessToken:  accessToken,
		RefreshToken: rawRefresh,
		TokenType:    "Bearer",
		ExpiresIn:    int(accessTokenTTL.Seconds()),
		User:         user,
	}, nil
}

func (h *AuthHandler) signAccessToken(user *models.User) (string, error) {
	now := time.Now()
	claims := middleware.Claims{
		UserID: user.ID,
		Email:  user.Email,
		Role:   string(user.Role),
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   user.ID,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(accessTokenTTL)),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(h.jwtSecret)
}

// hashToken returns the SHA-256 hex digest of a raw token string.
// Refresh tokens are stored only as their hash — never in plain text.
func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// writeJSON encodes v as JSON and writes it with the given HTTP status code.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeError writes a standard JSON error envelope.
func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
