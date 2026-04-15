package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.uber.org/zap"

	"gitlab.com/w11ga/event-driven-ecommerce/notification/internal/email"
	"gitlab.com/w11ga/event-driven-ecommerce/notification/internal/templates"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/broker"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/config"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/events"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/health"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/middleware"
)

func main() {
	// ---- Config & Logger --------------------------------------------------
	cfg, err := config.LoadNotification()
	if err != nil {
		fmt.Fprintf(os.Stderr, "notification-service: config error: %v\n", err)
		os.Exit(1)
	}

	logger, err := middleware.NewLogger("notification-service")
	if err != nil {
		fmt.Fprintf(os.Stderr, "notification-service: logger init: %v\n", err)
		os.Exit(1)
	}
	defer logger.Sync() //nolint:errcheck

	// ---- Template engine --------------------------------------------------
	tmplEngine, err := templates.NewEngine()
	if err != nil {
		logger.Fatal("notification-service: template engine init failed", zap.Error(err))
	}

	// ---- Email sender -----------------------------------------------------
	sender := email.NewSender(email.Config{
		Host:      cfg.SMTPHost,
		Port:      cfg.SMTPPort,
		User:      cfg.SMTPUser,
		Pass:      cfg.SMTPPass,
		FromEmail: cfg.FromEmail,
	}, logger)

	// ---- RabbitMQ ---------------------------------------------------------
	ctx := context.Background()
	_ = ctx // used implicitly in consumers below

	mq, err := broker.New(cfg.RabbitMQURL, logger)
	if err != nil {
		logger.Fatal("notification-service: rabbitmq connect failed", zap.Error(err))
	}
	defer mq.Close()

	// ---- Event consumers --------------------------------------------------

	// order.confirmed → send order confirmation email.
	if err := mq.Consume(
		"notification.order.confirmed",
		events.OrderConfirmed,
		func(_ context.Context, e events.Event) error {
			var p events.OrderConfirmedPayload
			if err := recastPayload(e.Payload, &p); err != nil {
				logger.Error("notification: unmarshal OrderConfirmed payload", zap.Error(err))
				return err
			}
			logger.Info("notification: sending order confirmation",
				zap.String("order_id", p.OrderID),
				zap.String("user_id", p.UserID),
			)

			body, err := tmplEngine.Render(templates.OrderConfirmation, map[string]any{
				"FromEmail":   cfg.FromEmail,
				"OrderID":     p.OrderID,
				"UserID":      p.UserID,
				"ConfirmedAt": p.ConfirmedAt.Format(time.RFC1123),
			})
			if err != nil {
				logger.Error("notification: render order confirmation template", zap.Error(err))
				return err
			}

			subject := fmt.Sprintf("Order #%s Confirmed", p.OrderID)
			// Recipient email is not part of OrderConfirmedPayload; the user
			// service owns that data. For now we route to a placeholder derived
			// from user_id. A production system would look up the address via
			// the user service or embed it in the event payload.
			to := fmt.Sprintf("%s@customers.internal", p.UserID)
			if err := sender.Send(to, subject, body); err != nil {
				logger.Error("notification: send order confirmation email",
					zap.String("order_id", p.OrderID),
					zap.Error(err),
				)
				return err
			}
			return nil
		},
	); err != nil {
		logger.Fatal("notification-service: consumer start failed", zap.Error(err))
	}

	// order.cancelled → send cancellation notice.
	if err := mq.Consume(
		"notification.order.cancelled",
		events.OrderCancelled,
		func(_ context.Context, e events.Event) error {
			var p events.OrderCancelledPayload
			if err := recastPayload(e.Payload, &p); err != nil {
				logger.Error("notification: unmarshal OrderCancelled payload", zap.Error(err))
				return err
			}
			logger.Info("notification: sending cancellation notice",
				zap.String("order_id", p.OrderID),
				zap.String("reason", p.Reason),
			)

			// OrderCancelledPayload does not carry a user_id or recipient email.
			// We reuse the PaymentFailure template which already models the
			// cancellation/failure scenario (OrderID + Reason).
			body, err := tmplEngine.Render(templates.PaymentFailure, map[string]any{
				"FromEmail": cfg.FromEmail,
				"OrderID":   p.OrderID,
				"PaymentID": "",
				"Reason":    p.Reason,
			})
			if err != nil {
				logger.Error("notification: render order cancelled template", zap.Error(err))
				return err
			}

			subject := fmt.Sprintf("Order #%s Cancelled", p.OrderID)
			// Without a user email in the payload we log and skip sending.
			// When the payload is extended to include UserEmail this call will
			// use it directly.
			logger.Warn("notification: order.cancelled — no user email in payload, skipping SMTP",
				zap.String("order_id", p.OrderID),
				zap.String("rendered_body_length", fmt.Sprintf("%d bytes", len(body))),
				zap.String("subject", subject),
			)
			return nil
		},
	); err != nil {
		logger.Fatal("notification-service: consumer start failed", zap.Error(err))
	}

	// payment.completed → send payment receipt.
	if err := mq.Consume(
		"notification.payment.completed",
		events.PaymentCompleted,
		func(_ context.Context, e events.Event) error {
			var p events.PaymentCompletedPayload
			if err := recastPayload(e.Payload, &p); err != nil {
				logger.Error("notification: unmarshal PaymentCompleted payload", zap.Error(err))
				return err
			}
			logger.Info("notification: sending payment receipt",
				zap.String("order_id", p.OrderID),
				zap.String("payment_id", p.PaymentID),
				zap.Float64("amount", p.Amount),
			)

			body, err := tmplEngine.Render(templates.OrderReceipt, map[string]any{
				"FromEmail":     cfg.FromEmail,
				"OrderID":       p.OrderID,
				"PaymentID":     p.PaymentID,
				"TransactionID": p.TransactionID,
				"Amount":        fmt.Sprintf("%.2f", p.Amount),
			})
			if err != nil {
				logger.Error("notification: render payment receipt template", zap.Error(err))
				return err
			}

			subject := fmt.Sprintf("Payment Receipt for Order #%s", p.OrderID)
			// Same note as order.cancelled: PaymentCompletedPayload does not
			// carry the recipient email address. Log the intent and skip SMTP
			// until the payload or a user lookup provides the address.
			logger.Warn("notification: payment.completed — no user email in payload, skipping SMTP",
				zap.String("order_id", p.OrderID),
				zap.String("payment_id", p.PaymentID),
				zap.String("rendered_body_length", fmt.Sprintf("%d bytes", len(body))),
				zap.String("subject", subject),
			)
			return nil
		},
	); err != nil {
		logger.Fatal("notification-service: consumer start failed", zap.Error(err))
	}

	// ---- Router (minimal — no DB/Redis needed) ----------------------------
	r := chi.NewRouter()

	r.Use(chimiddleware.Recoverer)
	r.Use(chimiddleware.RealIP)
	r.Use(middleware.CorrelationID)
	r.Use(middleware.RequestLogger(logger))

	// Health check without DB/Redis dependencies.
	checker := health.New(nil, nil, mq)
	r.Get("/health", checker.Handler())
	r.Handle("/metrics", promhttp.Handler())

	// ---- HTTP server with graceful shutdown -------------------------------
	srv := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      r,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		logger.Info("notification-service starting", zap.String("port", cfg.Port))
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Fatal("notification-service listen failed", zap.Error(err))
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	logger.Info("notification-service shutting down")
	shutCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutCtx); err != nil {
		logger.Error("notification-service shutdown error", zap.Error(err))
	}
	logger.Info("notification-service stopped")
}

// recastPayload round-trips an any payload through JSON to unmarshal it into
// the strongly-typed target struct. This is necessary because event payloads
// are unmarshalled as map[string]any by the broker consumer.
func recastPayload(src any, dst any) error {
	b, err := json.Marshal(src)
	if err != nil {
		return fmt.Errorf("recastPayload: marshal: %w", err)
	}
	return json.Unmarshal(b, dst)
}
