package handlers

import (
	"encoding/json"
	"net/http"
	"time"

	"go.uber.org/zap"

	"gitlab.com/w11ga/event-driven-ecommerce/analytics/internal"
)

const dateLayout = "2006-01-02"

// AnalyticsHandler serves all analytics query endpoints.
type AnalyticsHandler struct {
	agg *internal.Aggregator
	log *zap.Logger
}

// NewAnalyticsHandler constructs an AnalyticsHandler.
func NewAnalyticsHandler(agg *internal.Aggregator, log *zap.Logger) *AnalyticsHandler {
	return &AnalyticsHandler{agg: agg, log: log}
}

// Revenue handles GET /analytics/revenue?from=YYYY-MM-DD&to=YYYY-MM-DD
func (h *AnalyticsHandler) Revenue(w http.ResponseWriter, r *http.Request) {
	from, to, ok := parseDateRange(w, r)
	if !ok {
		return
	}

	data, err := h.agg.Revenue(r.Context(), from, to)
	if err != nil {
		h.log.Error("analytics: revenue query failed", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "query failed")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"from":    from.Format(dateLayout),
		"to":      to.Format(dateLayout),
		"data":    data,
		"records": len(data),
	})
}

// Orders handles GET /analytics/orders?from=YYYY-MM-DD&to=YYYY-MM-DD
func (h *AnalyticsHandler) Orders(w http.ResponseWriter, r *http.Request) {
	from, to, ok := parseDateRange(w, r)
	if !ok {
		return
	}

	data, err := h.agg.Orders(r.Context(), from, to)
	if err != nil {
		h.log.Error("analytics: orders query failed", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "query failed")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"from":    from.Format(dateLayout),
		"to":      to.Format(dateLayout),
		"data":    data,
		"records": len(data),
	})
}

// TopProducts handles GET /analytics/products/top
func (h *AnalyticsHandler) TopProducts(w http.ResponseWriter, r *http.Request) {
	data, err := h.agg.TopProducts(r.Context())
	if err != nil {
		h.log.Error("analytics: top products query failed", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "query failed")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"products": data,
		"total":    len(data),
	})
}

// UserCohorts handles GET /analytics/users/cohorts
func (h *AnalyticsHandler) UserCohorts(w http.ResponseWriter, r *http.Request) {
	data, err := h.agg.UserCohorts(r.Context())
	if err != nil {
		h.log.Error("analytics: cohorts query failed", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "query failed")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"cohorts": data,
		"weeks":   len(data),
	})
}

// ---- helpers ----------------------------------------------------------------

// parseDateRange extracts and validates from/to query params.
// Defaults: from = 30 days ago, to = today.
func parseDateRange(w http.ResponseWriter, r *http.Request) (from, to time.Time, ok bool) {
	now := time.Now().UTC()

	fromStr := r.URL.Query().Get("from")
	toStr := r.URL.Query().Get("to")

	if fromStr == "" {
		from = now.AddDate(0, 0, -30)
	} else {
		var err error
		from, err = time.Parse(dateLayout, fromStr)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid 'from' date, expected YYYY-MM-DD")
			return time.Time{}, time.Time{}, false
		}
	}

	if toStr == "" {
		to = now
	} else {
		var err error
		to, err = time.Parse(dateLayout, toStr)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid 'to' date, expected YYYY-MM-DD")
			return time.Time{}, time.Time{}, false
		}
	}

	if to.Before(from) {
		writeError(w, http.StatusBadRequest, "'to' must be >= 'from'")
		return time.Time{}, time.Time{}, false
	}

	return from, to, true
}

func writeJSON(w http.ResponseWriter, code int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}
