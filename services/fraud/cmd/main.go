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
	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"

	"gitlab.com/w11ga/event-driven-ecommerce/fraud/internal"
	"gitlab.com/w11ga/event-driven-ecommerce/fraud/internal/consumers"
	"gitlab.com/w11ga/event-driven-ecommerce/fraud/internal/handlers"
	sharedmw "gitlab.com/w11ga/event-driven-ecommerce/shared/middleware"
)

func main() {
	logger, _ := sharedmw.NewLogger("fraud-service")
	defer logger.Sync() //nolint:errcheck

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// ---- Database ----------------------------------------------------------
	dbURL := getEnv("FRAUD_DATABASE_URL", "postgres://postgres:postgres@localhost:5432/fraud?sslmode=disable")
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		logger.Fatal("fraud: db connect failed", zap.Error(err))
	}
	defer pool.Close()

	// ---- Redis -------------------------------------------------------------
	redisURL := getEnv("REDIS_URL", "redis://localhost:6379")
	opt, err := redis.ParseURL(redisURL)
	if err != nil {
		logger.Fatal("fraud: redis url parse failed", zap.Error(err))
	}
	rdb := redis.NewClient(opt)
	defer rdb.Close()

	// ---- RabbitMQ ----------------------------------------------------------
	rabbitURL := getEnv("RABBITMQ_URL", "amqp://guest:guest@localhost:5672/")
	conn, err := amqp.Dial(rabbitURL)
	if err != nil {
		logger.Fatal("fraud: rabbitmq connect failed", zap.Error(err))
	}
	defer conn.Close()

	// ---- Core domain -------------------------------------------------------
	detector := internal.NewDetector(pool, rdb, logger)
	consumer := consumers.NewFraudConsumer(conn, detector, logger)
	h := handlers.NewFraudHandler(detector, logger)

	// Start consumer in background.
	go func() {
		if err := consumer.Start(ctx); err != nil && ctx.Err() == nil {
			logger.Error("fraud: consumer exited", zap.Error(err))
		}
	}()

	// ---- HTTP server -------------------------------------------------------
	port := getEnv("FRAUD_SERVICE_PORT", "8007")
	r := chi.NewRouter()
	r.Use(chimiddleware.Recoverer)
	r.Use(chimiddleware.RealIP)
	r.Use(sharedmw.CorrelationID)
	r.Use(sharedmw.RequestLogger(logger))

	r.Get("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"status":"ok","service":"fraud"}`)
	})
	r.Get("/fraud/orders/{id}", h.GetOrderFraud)
	r.Get("/fraud/alerts", h.ListAlerts)
	r.Handle("/metrics", promhttp.Handler())

	srv := &http.Server{
		Addr:         ":" + port,
		Handler:      r,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		logger.Info("fraud-service starting", zap.String("port", port))
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Fatal("fraud: listen failed", zap.Error(err))
		}
	}()

	<-ctx.Done()
	logger.Info("fraud-service shutting down")
	shutCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutCtx); err != nil {
		logger.Error("fraud: shutdown error", zap.Error(err))
	}
	logger.Info("fraud-service stopped")
}

func getEnv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
