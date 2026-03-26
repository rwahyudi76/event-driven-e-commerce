package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"gitlab.com/w11ga/event-driven-ecommerce/order/internal/models"
	"gitlab.com/w11ga/event-driven-ecommerce/order/internal/repository"
	"gitlab.com/w11ga/event-driven-ecommerce/order/internal/saga"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/middleware"
)

// OrderHandler wires HTTP routes for the order service.
type OrderHandler struct {
	orders *repository.OrderRepo
	sagas  *repository.SagaRepo
	orch   *saga.Orchestrator
	logger *zap.Logger
}

// NewOrderHandler constructs an OrderHandler and registers routes on r.
func NewOrderHandler(
	r chi.Router,
	orders *repository.OrderRepo,
	sagas *repository.SagaRepo,
	orch *saga.Orchestrator,
	logger *zap.Logger,
) *OrderHandler {
	h := &OrderHandler{orders: orders, sagas: sagas, orch: orch, logger: logger}
	r.Post("/", h.CreateOrder)
	r.Get("/", h.ListOrders)
	r.Get("/{id}", h.GetOrder)
	return h
}

// CreateOrder handles POST /orders.
// It validates the request, persists the order, initialises the saga state,
// and hands off to the orchestrator which publishes order.created.
func (h *OrderHandler) CreateOrder(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	if userID == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthenticated"})
		return
	}

	var req models.CreateOrderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	if err := req.Validate(); err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}

	order := &models.Order{
		ID:          uuid.NewString(),
		UserID:      userID,
		Status:      models.StatusPending,
		TotalAmount: models.TotalFor(req.Items),
		Items:       req.Items,
	}

	created, err := h.orders.Create(r.Context(), order)
	if err != nil {
		h.logger.Error("create order: db error", zap.Error(err))
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not create order"})
		return
	}

	// Initialise saga — orchestrator publishes order.created and saves saga row.
	if err := h.orch.OnOrderCreated(r.Context(), created); err != nil {
		h.logger.Error("create order: saga init failed", zap.String("order_id", created.ID), zap.Error(err))
		// Order row exists; saga will be retried by timeout checker.
	}

	writeJSON(w, http.StatusCreated, created)
}

// GetOrder handles GET /orders/:id.
// Returns the order together with its current saga state.
func (h *OrderHandler) GetOrder(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	if userID == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthenticated"})
		return
	}

	id := chi.URLParam(r, "id")
	order, err := h.orders.FindByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, models.ErrOrderNotFound) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "order not found"})
			return
		}
		h.logger.Error("get order: db error", zap.Error(err))
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}

	if order.UserID != userID {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "forbidden"})
		return
	}

	sagaState, err := h.sagas.GetSagaState(r.Context(), id)
	if err != nil && !errors.Is(err, models.ErrSagaNotFound) {
		h.logger.Warn("get order: saga state lookup failed", zap.Error(err))
	}

	writeJSON(w, http.StatusOK, models.OrderWithSaga{Order: order, SagaState: sagaState})
}

// ListOrders handles GET /orders — returns all orders for the authenticated user.
func (h *OrderHandler) ListOrders(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	if userID == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthenticated"})
		return
	}

	orders, err := h.orders.ListByUserID(r.Context(), userID)
	if err != nil {
		h.logger.Error("list orders: db error", zap.Error(err))
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	if orders == nil {
		orders = []*models.Order{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"orders":     orders,
		"count":      len(orders),
		"fetched_at": time.Now().UTC(),
	})
}

// writeJSON serialises v as JSON and writes it with the given status code.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
