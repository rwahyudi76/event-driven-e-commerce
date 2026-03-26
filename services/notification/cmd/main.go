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

	// ---- RabbitMQ ---------------------------------------------------------
	ctx := context.Background()
	_ = ctx // used implicitly in consumers below

	mq, err := broker.New(cfg.RabbitMQURL, logger)
	if err != nil {
		logger.Fatal("notification-service: rabbitmq connect failed", zap.Error(err))
	}
	defer mq.Close()

	// ---- Event consumers --------------------------------------------------
	// Send confirmation email on order confirmed.
	if err := mq.Consume(
		"notification.order.confirmed",
		events.OrderConfirmed,
		func(e events.Event) error {
			var p events.OrderConfirmedPayload
			if err := recastPayload(e.Payload, &p); err != nil {
				logger.Error("notification: unmarshal OrderConfirmed payload", zap.Error(err))
				return err
			}
			logger.Info("notification: sending order confirmation",
				zap.String("order_id", p.OrderID),
				zap.String("user_id", p.UserID),
			)
			// TODO: render email template + send via SMTP in Phase 1
			return nil
		},
	); err != nil {
		logger.Fatal("notification-service: consumer start failed", zap.Error(err))
	}

	// Send failure notification on order cancelled.
	if err := mq.Consume(
		"notification.order.cancelled",
		events.OrderCancelled,
		func(e events.Event) error {
			var p events.OrderCancelledPayload
			if err := recastPayload(e.Payload, &p); err != nil {
				return err
			}
			logger.Info("notification: sending cancellation notice",
				zap.String("order_id", p.OrderID),
				zap.String("reason", p.Reason),
			)
			// TODO: render email template + send via SMTP in Phase 1
			return nil
		},
	); err != nil {
		logger.Fatal("notification-service: consumer start failed", zap.Error(err))
	}

	// Payment completed — send receipt.
	if err := mq.Consume(
		"notification.payment.completed",
		events.PaymentCompleted,
		func(e events.Event) error {
			var p events.PaymentCompletedPayload
			if err := recastPayload(e.Payload, &p); err != nil {
				return err
			}
			logger.Info("notification: sending payment receipt",
				zap.String("order_id", p.OrderID),
				zap.String("payment_id", p.PaymentID),
				zap.Float64("amount", p.Amount),
			)
			// TODO: render receipt template + send in Phase 1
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
