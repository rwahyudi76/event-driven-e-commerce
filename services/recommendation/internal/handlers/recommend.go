package handlers

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"go.uber.org/zap"

	"gitlab.com/w11ga/event-driven-ecommerce/recommendation/internal"
)

// RecommendHandler serves GET /recommendations/{user_id}.
type RecommendHandler struct {
	engine *internal.Engine
	log    *zap.Logger
}

// NewRecommendHandler constructs a RecommendHandler.
func NewRecommendHandler(engine *internal.Engine, log *zap.Logger) *RecommendHandler {
	return &RecommendHandler{engine: engine, log: log}
}

// RecommendResponse is the JSON envelope returned to callers.
type RecommendResponse struct {
	UserID          string                     `json:"user_id"`
	Recommendations []internal.Recommendation `json:"recommendations"`
	Total           int                        `json:"total"`
}

// GetRecommendations handles GET /recommendations/{user_id}?limit=10
//
// Query params:
//   - limit (int, default 10, max 50): number of results to return
func (h *RecommendHandler) GetRecommendations(w http.ResponseWriter, r *http.Request) {
	userID := chi.URLParam(r, "user_id")
	if userID == "" {
		writeError(w, http.StatusBadRequest, "user_id is required")
		return
	}

	limit := 10
	if l := r.URL.Query().Get("limit"); l != "" {
		parsed, err := strconv.Atoi(l)
		if err != nil || parsed < 1 || parsed > 50 {
			writeError(w, http.StatusBadRequest, "limit must be between 1 and 50")
			return
		}
		limit = parsed
	}

	recs := h.engine.Recommend(userID, limit)

	h.log.Info("recommendation: served",
		zap.String("user_id", userID),
		zap.Int("count", len(recs)),
	)

	resp := RecommendResponse{
		UserID:          userID,
		Recommendations: recs,
		Total:           len(recs),
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(resp)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
