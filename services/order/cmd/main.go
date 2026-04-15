package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"

	"gitlab.com/w11ga/event-driven-ecommerce/order/internal/consumers"
	"gitlab.com/w11ga/event-driven-ecommerce/order/internal/repository"
	"gitlab.com/w11ga/event-driven-ecommerce/order/internal/saga"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/broker"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/lifecycle"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/config"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/health"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/metrics"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/middleware"
)

func main() {
	// ---- Config & Logger --------------------------------------------------
	cfg, err := config.LoadOrder()
	if err != nil {
		fmt.Fprintf(os.Stderr, "order-service: config error: %v\n", err)
		os.Exit(1)
	}

	logger, err := middleware.NewLogger("order-service")
	if err != nil {
		fmt.Fprintf(os.Stderr, "order-service: logger init: %v\n", err)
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
		logger.Fatal("order-service: db connect failed", zap.Error(err))
	}
	defer db.Close()

	if err := db.Ping(ctx); err != nil {
		logger.Fatal("order-service: db ping failed", zap.Error(err))
	}
	logger.Info("order-service: database connected")

	// ---- Redis ------------------------------------------------------------
	opt, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		logger.Fatal("order-service: invalid redis URL", zap.Error(err))
	}
	opt.PoolSize = 20
	opt.MinIdleConns = 5
	rdb := redis.NewClient(opt)
	defer rdb.Close()

	if err := rdb.Ping(ctx).Err(); err != nil {
		logger.Fatal("order-service: redis ping failed", zap.Error(err))
	}
	logger.Info("order-service: redis connected")

	// ---- RabbitMQ ---------------------------------------------------------
	mq, err := broker.New(cfg.RabbitMQURL, logger)
	if err != nil {
		logger.Fatal("order-service: rabbitmq connect failed", zap.Error(err))
	}
	defer mq.Close()

	// ---- Repositories & Saga Orchestrator ---------------------------------
	orderRepo := repository.NewOrderRepo(db)
	sagaRepo := repository.NewSagaRepo(db)
	orch := saga.NewOrchestrator(orderRepo, sagaRepo, mq, logger)

	// ---- Event consumers (saga orchestration responses) -------------------
	consumer := consumers.NewOrderConsumer(orch, mq, logger)
	if err := consumer.RegisterAll(); err != nil {
		logger.Fatal("order-service: consumer registration failed", zap.Error(err))
	}

	// Background saga timeout checker — auto-cancel stuck sagas every minute.
	go func() {
		ticker := time.NewTicker(1 * time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			if err := orch.CheckTimeouts(context.Background()); err != nil {
				logger.Error("saga timeout check failed", zap.Error(err))
			}
		}
	}()
	logger.Info("saga timeout checker started (interval: 1m)")

	// ---- Router -----------------------------------------------------------
	r := chi.NewRouter()

	met := metrics.New("order-service")
	r.Use(met.Middleware)
	r.Use(chimiddleware.Recoverer)
	r.Use(chimiddleware.RealIP)
	r.Use(middleware.CorrelationID)
	r.Use(middleware.RequestLogger(logger))

	checker := health.New(db, rdb, mq)
	r.Get("/health", checker.Handler())
	r.Handle("/metrics", promhttp.Handler())

	// Order endpoints (all require auth — handled at gateway level).
	r.Post("/", notImplemented("create-order"))
	r.Get("/", notImplemented("list-orders"))
	r.Get("/{id}", notImplemented("get-order"))
	r.Post("/{id}/cancel", notImplemented("cancel-order"))

	// ---- HTTP server with graceful shutdown -------------------------------
	srv := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      r,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		logger.Info("order-service starting", zap.String("port", cfg.Port))
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Fatal("order-service listen failed", zap.Error(err))
		}
	}()

	// Graceful shutdown: drain HTTP + wait for in-flight consumers + close resources LIFO
	mgr := lifecycle.New(logger)
	mgr.Register(mq)                           // close RabbitMQ last (drain consumers)
	mgr.RegisterFunc(func() { rdb.Close() })   // redis.Client.Close() returns error; wrap it
	mgr.Register(db)                           // close DB pool
	mgr.Wait(srv)
	logger.Info("order-service stopped")
}

func notImplemented(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotImplemented)
		fmt.Fprintf(w, `{"error":"not implemented","handler":%q}`, name)
	}
}
