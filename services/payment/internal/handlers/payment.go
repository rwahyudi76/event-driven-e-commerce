package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"gitlab.com/w11ga/event-driven-ecommerce/payment/internal/models"
	"gitlab.com/w11ga/event-driven-ecommerce/payment/internal/psp"
	"gitlab.com/w11ga/event-driven-ecommerce/payment/internal/repository"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/broker"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/events"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/middleware"
)

// PaymentHandler wires HTTP routes for the payment service.
type PaymentHandler struct {
	payments repository.PaymentRepository
	provider psp.PSP
	mq       *broker.Client
	logger   *zap.Logger
}

// NewPaymentHandler constructs a PaymentHandler and registers routes on r.
func NewPaymentHandler(
	r chi.Router,
	payments repository.PaymentRepository,
	provider psp.PSP,
	mq *broker.Client,
	logger *zap.Logger,
) *PaymentHandler {
	h := &PaymentHandler{payments: payments, provider: provider, mq: mq, logger: logger}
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

	// Charge via PSP asynchronously so the HTTP response is not blocked.
	go ChargeAndPublish(context.Background(), created, h.payments, h.provider, h.mq, h.logger)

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

// ChargeAndPublish sends a charge request to the PSP, persists the outcome,
// and publishes payment.completed or payment.failed.
//
// It is exported so that the payment consumer can reuse the same logic path
// without duplicating PSP-dispatch code. The caller decides the context
// lifetime — the consumer passes a background context because the goroutine
// runs after the AMQP ack.
func ChargeAndPublish(
	ctx context.Context,
	p *models.Payment,
	repo repository.PaymentRepository,
	provider psp.PSP,
	mq *broker.Client,
	logger *zap.Logger,
) {
	req := psp.ChargeRequest{
		PaymentID:     p.ID,
		OrderID:       p.OrderID,
		Amount:        p.Amount,
		Currency:      "USD", // default until currency is carried on the order payload
		PaymentMethod: string(p.PaymentMethod),
	}

	result, err := provider.Charge(ctx, req)
	if err != nil {
		chargeErr := &psp.ChargeError{}
		reason := "gateway error"
		if errors.As(err, &chargeErr) {
			reason = chargeErr.Message
		}

		if _, dbErr := repo.UpdateStatus(ctx, p.ID, models.PaymentStatusFailed, "", reason); dbErr != nil {
			logger.Error("charge: update status failed after PSP decline",
				zap.String("payment_id", p.ID),
				zap.Error(dbErr),
			)
			return
		}

		payload := events.PaymentFailedPayload{
			OrderID:   p.OrderID,
			PaymentID: p.ID,
			Reason:    reason,
		}
		evt := events.NewEvent(events.PaymentFailed, p.OrderID, payload)
		if pubErr := mq.Publish(ctx, evt, events.PaymentFailed); pubErr != nil {
			logger.Error("charge: publish payment.failed failed",
				zap.String("payment_id", p.ID),
				zap.Error(pubErr),
			)
		}
		logger.Info("payment charge declined",
			zap.String("payment_id", p.ID),
			zap.String("order_id", p.OrderID),
			zap.String("reason", reason),
		)
		return
	}

	// Successful charge — persist transaction ID and transition to completed.
	if _, dbErr := repo.UpdateStatus(ctx, p.ID, models.PaymentStatusCompleted, result.TransactionID, ""); dbErr != nil {
		logger.Error("charge: update status failed after PSP success",
			zap.String("payment_id", p.ID),
			zap.Error(dbErr),
		)
		return
	}

	payload := events.PaymentCompletedPayload{
		OrderID:       p.OrderID,
		PaymentID:     p.ID,
		Amount:        p.Amount,
		TransactionID: result.TransactionID,
	}
	evt := events.NewEvent(events.PaymentCompleted, p.OrderID, payload)
	if pubErr := mq.Publish(ctx, evt, events.PaymentCompleted); pubErr != nil {
		logger.Error("charge: publish payment.completed failed",
			zap.String("payment_id", p.ID),
			zap.Error(pubErr),
		)
		return
	}

	logger.Info("payment charge succeeded",
		zap.String("payment_id", p.ID),
		zap.String("order_id", p.OrderID),
		zap.String("transaction_id", result.TransactionID),
	)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
