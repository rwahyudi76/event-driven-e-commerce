package handlers

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"gitlab.com/w11ga/event-driven-ecommerce/fraud/internal"
)

// FraudHandler serves fraud query endpoints.
type FraudHandler struct {
	detector *internal.Detector
	log      *zap.Logger
}

// NewFraudHandler constructs a FraudHandler.
func NewFraudHandler(detector *internal.Detector, log *zap.Logger) *FraudHandler {
	return &FraudHandler{detector: detector, log: log}
}

// GetOrderFraud handles GET /fraud/orders/{id}
// Returns the fraud score and flags for a specific order.
func (h *FraudHandler) GetOrderFraud(w http.ResponseWriter, r *http.Request) {
	orderID := chi.URLParam(r, "id")
	if orderID == "" {
		writeError(w, http.StatusBadRequest, "order id is required")
		return
	}

	result, err := h.detector.GetResult(r.Context(), orderID)
	if err != nil {
		if err == pgx.ErrNoRows {
			writeError(w, http.StatusNotFound, "fraud result not found for order")
			return
		}
		h.log.Error("fraud: get result error", zap.String("order_id", orderID), zap.Error(err))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	writeJSON(w, http.StatusOK, result)
}

// ListAlerts handles GET /fraud/alerts?limit=50
// Returns all flagged orders, newest first.
func (h *FraudHandler) ListAlerts(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if l := r.URL.Query().Get("limit"); l != "" {
		parsed, err := strconv.Atoi(l)
		if err != nil || parsed < 1 || parsed > 500 {
			writeError(w, http.StatusBadRequest, "limit must be between 1 and 500")
			return
		}
		limit = parsed
	}

	results, err := h.detector.ListFlagged(r.Context(), limit)
	if err != nil {
		h.log.Error("fraud: list flagged error", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"alerts": results,
		"total":  len(results),
	})
}

func writeJSON(w http.ResponseWriter, code int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}
