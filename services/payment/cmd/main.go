package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"

	"gitlab.com/w11ga/event-driven-ecommerce/payment/internal/consumers"
	"gitlab.com/w11ga/event-driven-ecommerce/payment/internal/handlers"
	internalmw "gitlab.com/w11ga/event-driven-ecommerce/payment/internal/middleware"
	"gitlab.com/w11ga/event-driven-ecommerce/payment/internal/psp"
	"gitlab.com/w11ga/event-driven-ecommerce/payment/internal/repository"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/broker"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/config"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/health"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/metrics"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/middleware"
)

func main() {
	// ---- Config & Logger --------------------------------------------------
	cfg, err := config.LoadPayment()
	if err != nil {
		fmt.Fprintf(os.Stderr, "payment-service: config error: %v\n", err)
		os.Exit(1)
	}

	logger, err := middleware.NewLogger("payment-service")
	if err != nil {
		fmt.Fprintf(os.Stderr, "payment-service: logger init: %v\n", err)
		os.Exit(1)
	}
	defer logger.Sync() //nolint:errcheck

	// ---- PostgreSQL -------------------------------------------------------
	ctx := context.Background()
	poolCfg, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		logger.Fatal("failed to parse db config", zap.Error(err))
	}
	poolCfg.MaxConns = 20
	poolCfg.MinConns = 5
	poolCfg.MaxConnLifetime = 5 * time.Minute
	poolCfg.MaxConnIdleTime = 2 * time.Minute
	db, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		logger.Fatal("payment-service: db connect failed", zap.Error(err))
	}
	defer db.Close()

	if err := db.Ping(ctx); err != nil {
		logger.Fatal("payment-service: db ping failed", zap.Error(err))
	}
	logger.Info("payment-service: database connected")

	// ---- Redis ------------------------------------------------------------
	opt, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		logger.Fatal("payment-service: invalid redis URL", zap.Error(err))
	}
	opt.PoolSize = 20
	opt.MinIdleConns = 5
	rdb := redis.NewClient(opt)
	defer rdb.Close()

	if err := rdb.Ping(ctx).Err(); err != nil {
		logger.Fatal("payment-service: redis ping failed", zap.Error(err))
	}
	logger.Info("payment-service: redis connected")

	// ---- RabbitMQ ---------------------------------------------------------
	mq, err := broker.New(cfg.RabbitMQURL, logger)
	if err != nil {
		logger.Fatal("payment-service: rabbitmq connect failed", zap.Error(err))
	}
	defer mq.Close()

	// ---- Domain dependencies ----------------------------------------------
	paymentRepo := repository.NewPaymentRepo(db)
	idempotency := internalmw.NewIdempotencyMiddleware(rdb, logger)
	provider := psp.NewSimulatedPSP()

	// ---- Event consumers --------------------------------------------------
	consumer := consumers.NewPaymentConsumer(paymentRepo, provider, mq, idempotency, logger)
	if err := consumer.RegisterAll(); err != nil {
		logger.Fatal("payment-service: consumer registration failed", zap.Error(err))
	}

	// ---- Router -----------------------------------------------------------
	r := chi.NewRouter()

	met := metrics.New("payment-service")
	r.Use(met.Middleware)
	r.Use(chimiddleware.Recoverer)
	r.Use(chimiddleware.RealIP)
	r.Use(middleware.CorrelationID)
	r.Use(middleware.RequestLogger(logger))

	checker := health.New(db, rdb, mq)
	r.Get("/health", checker.Handler())
	r.Handle("/metrics", promhttp.Handler())

	// Payment endpoints — wired through PaymentHandler.
	handlers.NewPaymentHandler(r, paymentRepo, provider, mq, logger)

	// PSP webhook endpoint (public — no auth header from external PSP).
	r.Post("/webhook", notImplemented("payment-webhook"))

	// ---- HTTP server with graceful shutdown -------------------------------
	srv := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      r,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		logger.Info("payment-service starting", zap.String("port", cfg.Port))
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Fatal("payment-service listen failed", zap.Error(err))
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	logger.Info("payment-service shutting down")
	shutCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutCtx); err != nil {
		logger.Error("payment-service shutdown error", zap.Error(err))
	}
	logger.Info("payment-service stopped")
}

func notImplemented(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotImplemented)
		fmt.Fprintf(w, `{"error":"not implemented","handler":%q}`, name)
	}
}
