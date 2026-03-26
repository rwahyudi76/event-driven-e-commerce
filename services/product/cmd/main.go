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

	"gitlab.com/w11ga/event-driven-ecommerce/shared/broker"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/config"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/events"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/health"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/metrics"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/middleware"
)

func main() {
	// ---- Config & Logger --------------------------------------------------
	cfg, err := config.LoadProduct()
	if err != nil {
		fmt.Fprintf(os.Stderr, "product-service: config error: %v\n", err)
		os.Exit(1)
	}

	logger, err := middleware.NewLogger("product-service")
	if err != nil {
		fmt.Fprintf(os.Stderr, "product-service: logger init: %v\n", err)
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
		logger.Fatal("product-service: db connect failed", zap.Error(err))
	}
	defer db.Close()

	if err := db.Ping(ctx); err != nil {
		logger.Fatal("product-service: db ping failed", zap.Error(err))
	}
	logger.Info("product-service: database connected")

	// ---- Redis ------------------------------------------------------------
	opt, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		logger.Fatal("product-service: invalid redis URL", zap.Error(err))
	}
	opt.PoolSize = 20
	opt.MinIdleConns = 5
	rdb := redis.NewClient(opt)
	defer rdb.Close()

	if err := rdb.Ping(ctx).Err(); err != nil {
		logger.Fatal("product-service: redis ping failed", zap.Error(err))
	}
	logger.Info("product-service: redis connected")

	// ---- RabbitMQ ---------------------------------------------------------
	mq, err := broker.New(cfg.RabbitMQURL, logger)
	if err != nil {
		logger.Fatal("product-service: rabbitmq connect failed", zap.Error(err))
	}
	defer mq.Close()

	// ---- Event consumers --------------------------------------------------
	// Reserve stock when an order is created.
	if err := mq.Consume(
		"product.order.created",
		events.OrderCreated,
		func(ctx context.Context, e events.Event) error {
			logger.Info("product-service: received order.created",
				zap.String("event_id", e.ID),
				zap.String("correlation_id", e.CorrelationID),
			)
			// TODO: implement stock reservation logic in Phase 1
			return nil
		},
	); err != nil {
		logger.Fatal("product-service: consumer start failed", zap.Error(err))
	}

	// Release stock when an order is cancelled.
	if err := mq.Consume(
		"product.order.cancelled",
		events.OrderCancelled,
		func(ctx context.Context, e events.Event) error {
			logger.Info("product-service: received order.cancelled",
				zap.String("event_id", e.ID),
			)
			// TODO: implement stock release logic in Phase 1
			return nil
		},
	); err != nil {
		logger.Fatal("product-service: consumer start failed", zap.Error(err))
	}

	// ---- Router -----------------------------------------------------------
	r := chi.NewRouter()

	met := metrics.New("product-service")
	r.Use(met.Middleware)
	r.Use(chimiddleware.Recoverer)
	r.Use(chimiddleware.RealIP)
	r.Use(middleware.CorrelationID)
	r.Use(middleware.RequestLogger(logger))

	checker := health.New(db, rdb, mq)
	r.Get("/health", checker.Handler())
	r.Handle("/metrics", promhttp.Handler())

	// Product endpoints
	r.Get("/", notImplemented("list-products"))
	r.Post("/", notImplemented("create-product"))
	r.Get("/{id}", notImplemented("get-product"))
	r.Put("/{id}", notImplemented("update-product"))
	r.Delete("/{id}", notImplemented("delete-product"))
	r.Get("/{id}/inventory", notImplemented("get-inventory"))

	// ---- HTTP server with graceful shutdown -------------------------------
	srv := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      r,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		logger.Info("product-service starting", zap.String("port", cfg.Port))
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Fatal("product-service listen failed", zap.Error(err))
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	logger.Info("product-service shutting down")
	shutCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutCtx); err != nil {
		logger.Error("product-service shutdown error", zap.Error(err))
	}
	logger.Info("product-service stopped")
}

func notImplemented(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotImplemented)
		fmt.Fprintf(w, `{"error":"not implemented","handler":%q}`, name)
	}
}
