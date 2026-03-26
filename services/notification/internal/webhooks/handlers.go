package webhooks

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"go.uber.org/zap"
)

// Handler exposes REST endpoints for webhook management.
//
// Routes (to be mounted on a chi.Router by the caller):
//
//	POST   /webhooks              — register a new webhook
//	GET    /webhooks              — list all webhooks for the authenticated tenant
//	DELETE /webhooks/:id          — soft-delete a webhook
//	GET    /webhooks/:id/deliveries — delivery history for a webhook
type Handler struct {
	registry   *Registry
	dispatcher *Dispatcher
	logger     *zap.Logger
}

// NewHandler creates a Handler and registers all routes on r.
func NewHandler(r chi.Router, registry *Registry, dispatcher *Dispatcher, logger *zap.Logger) *Handler {
	h := &Handler{
		registry:   registry,
		dispatcher: dispatcher,
		logger:     logger,
	}

	r.Post("/webhooks", h.Register)
	r.Get("/webhooks", h.List)
	r.Delete("/webhooks/{id}", h.Delete)
	r.Get("/webhooks/{id}/deliveries", h.Deliveries)

	return h
}

// ---------------------------------------------------------------------------
// Request / response types
// ---------------------------------------------------------------------------

type registerRequest struct {
	URL    string   `json:"url"`
	Events []string `json:"events"`
	Secret string   `json:"secret"`
}

type registerResponse struct {
	Webhook *Webhook `json:"webhook"`
}

type listResponse struct {
	Webhooks []Webhook `json:"webhooks"`
	Count    int       `json:"count"`
}

type deliveriesResponse struct {
	Deliveries []DeliveryRecord `json:"deliveries"`
	Count      int              `json:"count"`
}

// ---------------------------------------------------------------------------
// POST /webhooks
// ---------------------------------------------------------------------------

// Register handles webhook registration.
// It expects the caller to supply a tenantID in the request context (set by
// the auth middleware). For this implementation we read it from the
// X-Tenant-ID header for simplicity; in production use a JWT claim.
func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("X-Tenant-ID")
	if tenantID == "" {
		writeJSONError(w, http.StatusUnauthorized, "X-Tenant-ID header required")
		return
	}

	var req registerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.URL == "" {
		writeJSONError(w, http.StatusUnprocessableEntity, "url is required")
		return
	}
	if len(req.Events) == 0 {
		writeJSONError(w, http.StatusUnprocessableEntity, "at least one event must be specified")
		return
	}
	if req.Secret == "" {
		writeJSONError(w, http.StatusUnprocessableEntity, "secret is required")
		return
	}

	webhook, err := h.registry.RegisterWebhook(r.Context(), tenantID, req.URL, req.Events, req.Secret)
	if err != nil {
		h.logger.Error("webhooks: register failed",
			zap.String("tenant_id", tenantID),
			zap.Error(err),
		)
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	// Never return the secret in the response body.
	webhook.Secret = ""

	h.logger.Info("webhook registered",
		zap.String("id", webhook.ID),
		zap.String("tenant_id", tenantID),
		zap.String("url", webhook.URL),
	)
	writeJSON(w, http.StatusCreated, registerResponse{Webhook: webhook})
}

// ---------------------------------------------------------------------------
// GET /webhooks
// ---------------------------------------------------------------------------

// List returns all active webhooks for the authenticated tenant.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("X-Tenant-ID")
	if tenantID == "" {
		writeJSONError(w, http.StatusUnauthorized, "X-Tenant-ID header required")
		return
	}

	webhooks, err := h.registry.ListWebhooks(r.Context(), tenantID)
	if err != nil {
		h.logger.Error("webhooks: list failed",
			zap.String("tenant_id", tenantID),
			zap.Error(err),
		)
		writeJSONError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if webhooks == nil {
		webhooks = []Webhook{}
	}
	// Strip secrets before serialisation.
	for i := range webhooks {
		webhooks[i].Secret = ""
	}

	writeJSON(w, http.StatusOK, listResponse{Webhooks: webhooks, Count: len(webhooks)})
}

// ---------------------------------------------------------------------------
// DELETE /webhooks/:id
// ---------------------------------------------------------------------------

// Delete soft-deletes a webhook by ID.
// Returns 403 if the webhook belongs to a different tenant.
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("X-Tenant-ID")
	if tenantID == "" {
		writeJSONError(w, http.StatusUnauthorized, "X-Tenant-ID header required")
		return
	}

	id := chi.URLParam(r, "id")

	// Verify ownership before deleting.
	wh, err := h.registry.GetWebhook(r.Context(), id)
	if err != nil {
		if errors.Is(err, ErrWebhookNotFound) {
			writeJSONError(w, http.StatusNotFound, "webhook not found")
			return
		}
		h.logger.Error("webhooks: get for delete failed", zap.Error(err))
		writeJSONError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if wh.TenantID != tenantID {
		writeJSONError(w, http.StatusForbidden, "forbidden")
		return
	}

	if err := h.registry.DeleteWebhook(r.Context(), id); err != nil {
		if errors.Is(err, ErrWebhookNotFound) {
			writeJSONError(w, http.StatusNotFound, "webhook not found")
			return
		}
		h.logger.Error("webhooks: delete failed", zap.String("id", id), zap.Error(err))
		writeJSONError(w, http.StatusInternalServerError, "internal error")
		return
	}

	h.logger.Info("webhook deleted", zap.String("id", id), zap.String("tenant_id", tenantID))
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted", "id": id})
}

// ---------------------------------------------------------------------------
// GET /webhooks/:id/deliveries
// ---------------------------------------------------------------------------

// Deliveries returns the delivery history for a single webhook.
func (h *Handler) Deliveries(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("X-Tenant-ID")
	if tenantID == "" {
		writeJSONError(w, http.StatusUnauthorized, "X-Tenant-ID header required")
		return
	}

	id := chi.URLParam(r, "id")

	// Verify ownership.
	wh, err := h.registry.GetWebhook(r.Context(), id)
	if err != nil {
		if errors.Is(err, ErrWebhookNotFound) {
			writeJSONError(w, http.StatusNotFound, "webhook not found")
			return
		}
		h.logger.Error("webhooks: get for deliveries failed", zap.Error(err))
		writeJSONError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if wh.TenantID != tenantID {
		writeJSONError(w, http.StatusForbidden, "forbidden")
		return
	}

	deliveries, err := h.dispatcher.ListDeliveries(r.Context(), id)
	if err != nil {
		h.logger.Error("webhooks: list deliveries failed",
			zap.String("webhook_id", id),
			zap.Error(err),
		)
		writeJSONError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if deliveries == nil {
		deliveries = []DeliveryRecord{}
	}

	writeJSON(w, http.StatusOK, deliveriesResponse{Deliveries: deliveries, Count: len(deliveries)})
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
