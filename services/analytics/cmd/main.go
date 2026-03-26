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

	"gitlab.com/w11ga/event-driven-ecommerce/analytics/internal"
	"gitlab.com/w11ga/event-driven-ecommerce/analytics/internal/handlers"
	sharedmw "gitlab.com/w11ga/event-driven-ecommerce/shared/middleware"
)

func main() {
	logger, _ := sharedmw.NewLogger("analytics-service")
	defer logger.Sync() //nolint:errcheck

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// Analytics reads from the order and payment databases (read replicas).
	dbURL := getEnv("ANALYTICS_DATABASE_URL", "postgres://postgres:postgres@localhost:5432/orders?sslmode=disable")
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		logger.Fatal("analytics: db connect failed", zap.Error(err))
	}
	defer pool.Close()

	redisURL := getEnv("REDIS_URL", "redis://localhost:6379")
	opt, err := redis.ParseURL(redisURL)
	if err != nil {
		logger.Fatal("analytics: redis url parse failed", zap.Error(err))
	}
	rdb := redis.NewClient(opt)
	defer rdb.Close()

	agg := internal.NewAggregator(pool, rdb, logger)
	h := handlers.NewAnalyticsHandler(agg, logger)

	port := getEnv("ANALYTICS_SERVICE_PORT", "8008")
	r := chi.NewRouter()
	r.Use(chimiddleware.Recoverer)
	r.Use(chimiddleware.RealIP)
	r.Use(sharedmw.CorrelationID)
	r.Use(sharedmw.RequestLogger(logger))

	r.Get("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"status":"ok","service":"analytics"}`)
	})

	r.Get("/analytics/revenue", h.Revenue)
	r.Get("/analytics/orders", h.Orders)
	r.Get("/analytics/products/top", h.TopProducts)
	r.Get("/analytics/users/cohorts", h.UserCohorts)
	r.Handle("/metrics", promhttp.Handler())

	srv := &http.Server{
		Addr:         ":" + port,
		Handler:      r,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 60 * time.Second, // analytics queries can be slower
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		logger.Info("analytics-service starting", zap.String("port", port))
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Fatal("analytics: listen failed", zap.Error(err))
		}
	}()

	<-ctx.Done()
	logger.Info("analytics-service shutting down")
	shutCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutCtx); err != nil {
		logger.Error("analytics: shutdown error", zap.Error(err))
	}
	logger.Info("analytics-service stopped")
}

func getEnv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
