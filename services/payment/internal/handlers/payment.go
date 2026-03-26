package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"gitlab.com/w11ga/event-driven-ecommerce/payment/internal/models"
	"gitlab.com/w11ga/event-driven-ecommerce/payment/internal/repository"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/broker"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/events"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/middleware"
)

// PaymentHandler wires HTTP routes for the payment service.
type PaymentHandler struct {
	payments *repository.PaymentRepo
	mq       *broker.Client
	logger   *zap.Logger
}

// NewPaymentHandler constructs a PaymentHandler and registers routes on r.
func NewPaymentHandler(
	r chi.Router,
	payments *repository.PaymentRepo,
	mq *broker.Client,
	logger *zap.Logger,
) *PaymentHandler {
	h := &PaymentHandler{payments: payments, mq: mq, logger: logger}
	r.Post("/", h.CreatePayment)
	r.Get("/{order_id}", h.GetPayment)
	return h
}

// CreatePayment handles POST /payments — a manual payment trigger.
// In the event-driven happy path, payments are auto-initiated by the consumer
// on stock_reserved. This endpoint allows manual / admin-triggered payments.
func (h *PaymentHandler) CreatePayment(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	if userID == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthenticated"})
		return
	}

	var req models.CreatePaymentRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	if err := req.Validate(); err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}

	// Idempotency guard at the DB level (Redis guard lives in the consumer path).
	exists, err := h.payments.ExistsForOrder(r.Context(), req.OrderID)
	if err != nil {
		h.logger.Error("create payment: existence check failed", zap.Error(err))
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	if exists {
		writeJSON(w, http.StatusConflict, map[string]string{"error": models.ErrDuplicatePayment.Error()})
		return
	}

	payment := &models.Payment{
		ID:            uuid.NewString(),
		OrderID:       req.OrderID,
		Amount:        req.Amount,
		Status:        models.PaymentStatusPending,
		PaymentMethod: req.PaymentMethod,
	}
	created, err := h.payments.Create(r.Context(), payment)
	if err != nil {
		h.logger.Error("create payment: db error", zap.Error(err))
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not create payment"})
		return
	}

	// Simulate asynchronously so the HTTP response is not blocked.
	go SimulateAndPublish(created, h.payments, h.mq, h.logger)

	writeJSON(w, http.StatusCreated, created)
}

// GetPayment handles GET /payments/:order_id.
func (h *PaymentHandler) GetPayment(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	if userID == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthenticated"})
		return
	}

	orderID := chi.URLParam(r, "order_id")
	payment, err := h.payments.FindByOrderID(r.Context(), orderID)
	if err != nil {
		if errors.Is(err, models.ErrPaymentNotFound) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "payment not found"})
			return
		}
		h.logger.Error("get payment: db error", zap.Error(err))
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}

	writeJSON(w, http.StatusOK, payment)
}

// SimulateAndPublish performs an 80% success / 20% failure simulation,
// persists the outcome, and publishes payment.completed or payment.failed.
// Exported so the payment consumer can call it directly.
func SimulateAndPublish(
	p *models.Payment,
	repo *repository.PaymentRepo,
	mq *broker.Client,
	logger *zap.Logger,
) {
	// 1-3 second delay to simulate payment gateway latency.
	delay := time.Duration(1+time.Now().UnixNano()%3) * time.Second
	time.Sleep(delay)

	ctx := context.Background()

	// 80% success: low-bit of nanoseconds is a cheap pseudo-random discriminator.
	success := time.Now().UnixNano()%10 < 8

	if success {
		txID := uuid.NewString()
		_, err := repo.UpdateStatus(ctx, p.ID, models.PaymentStatusCompleted, txID, "")
		if err != nil {
			logger.Error("simulate: update payment status failed", zap.Error(err))
			return
		}
		payload := events.PaymentCompletedPayload{
			OrderID:       p.OrderID,
			PaymentID:     p.ID,
			Amount:        p.Amount,
			TransactionID: txID,
		}
		evt := events.NewEvent(events.PaymentCompleted, p.OrderID, payload)
		if err := mq.Publish(ctx, evt, events.PaymentCompleted); err != nil {
			logger.Error("simulate: publish payment.completed failed", zap.Error(err))
			return
		}
		logger.Info("payment simulation: success",
			zap.String("payment_id", p.ID),
			zap.String("order_id", p.OrderID),
			zap.String("transaction_id", txID),
		)
	} else {
		reason := "simulated gateway decline"
		_, err := repo.UpdateStatus(ctx, p.ID, models.PaymentStatusFailed, "", reason)
		if err != nil {
			logger.Error("simulate: update payment status failed", zap.Error(err))
			return
		}
		payload := events.PaymentFailedPayload{
			OrderID:   p.OrderID,
			PaymentID: p.ID,
			Reason:    reason,
		}
		evt := events.NewEvent(events.PaymentFailed, p.OrderID, payload)
		if err := mq.Publish(ctx, evt, events.PaymentFailed); err != nil {
			logger.Error("simulate: publish payment.failed failed", zap.Error(err))
			return
		}
		logger.Info("payment simulation: failed",
			zap.String("payment_id", p.ID),
			zap.String("order_id", p.OrderID),
			zap.String("reason", reason),
		)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
