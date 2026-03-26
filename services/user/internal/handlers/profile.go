package handlers

import (
	"encoding/json"
	"errors"
	"net/http"

	"go.uber.org/zap"

	"gitlab.com/w11ga/event-driven-ecommerce/shared/middleware"
	"gitlab.com/w11ga/event-driven-ecommerce/user/internal/models"
	"gitlab.com/w11ga/event-driven-ecommerce/user/internal/repository"
)

// ProfileHandler handles authenticated profile reads and updates.
type ProfileHandler struct {
	repo   *repository.UserRepo
	logger *zap.Logger
}

// NewProfileHandler returns a wired ProfileHandler.
func NewProfileHandler(repo *repository.UserRepo, logger *zap.Logger) *ProfileHandler {
	return &ProfileHandler{repo: repo, logger: logger}
}

// GetProfile handles GET /me.
// Reads user_id from JWT claims (injected by AuthMiddleware) and returns the profile.
func (h *ProfileHandler) GetProfile(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthenticated")
		return
	}

	user, err := h.repo.FindByID(r.Context(), userID)
	if err != nil {
		if errors.Is(err, repository.ErrUserNotFound) {
			writeError(w, http.StatusNotFound, "user not found")
			return
		}
		h.logger.Error("get-profile: db error", zap.String("user_id", userID), zap.Error(err))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	writeJSON(w, http.StatusOK, profileResponse(user))
}

// UpdateProfile handles PUT /me.
// Accepts a partial JSON body: name and/or email fields. Unchanged fields
// are defaulted from the existing user row.
func (h *ProfileHandler) UpdateProfile(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthenticated")
		return
	}

	// Load current values so we can default omitted fields.
	current, err := h.repo.FindByID(r.Context(), userID)
	if err != nil {
		if errors.Is(err, repository.ErrUserNotFound) {
			writeError(w, http.StatusNotFound, "user not found")
			return
		}
		h.logger.Error("update-profile: find user failed", zap.String("user_id", userID), zap.Error(err))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	var req models.UpdateProfileRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	// Apply defaults for omitted fields.
	newName := current.Name
	if req.Name != "" {
		newName = req.Name
	}
	newEmail := current.Email
	if req.Email != "" {
		newEmail = req.Email
	}

	if newName == current.Name && newEmail == current.Email {
		// Nothing changed — return the current profile without a DB write.
		writeJSON(w, http.StatusOK, profileResponse(current))
		return
	}

	updated, err := h.repo.Update(r.Context(), userID, newName, newEmail)
	if err != nil {
		if errors.Is(err, repository.ErrEmailTaken) {
			writeError(w, http.StatusConflict, "email already in use by another account")
			return
		}
		h.logger.Error("update-profile: update failed", zap.String("user_id", userID), zap.Error(err))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	h.logger.Info("profile updated",
		zap.String("user_id", userID),
		zap.String("new_name", updated.Name),
		zap.String("new_email", updated.Email),
	)
	writeJSON(w, http.StatusOK, profileResponse(updated))
}

// profileResponse strips the password hash before sending to the client.
func profileResponse(u *models.User) map[string]any {
	return map[string]any{
		"id":         u.ID,
		"email":      u.Email,
		"name":       u.Name,
		"role":       u.Role,
		"is_active":  u.IsActive,
		"created_at": u.CreatedAt,
		"updated_at": u.UpdatedAt,
	}
}
