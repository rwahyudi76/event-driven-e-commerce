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
	"go.uber.org/zap"

	"gitlab.com/w11ga/event-driven-ecommerce/recommendation/internal"
	"gitlab.com/w11ga/event-driven-ecommerce/recommendation/internal/handlers"
	sharedmw "gitlab.com/w11ga/event-driven-ecommerce/shared/middleware"
)

func main() {
	logger, _ := sharedmw.NewLogger("recommendation-service")
	defer logger.Sync() //nolint:errcheck

	dbURL := getEnv("RECOMMENDATION_DATABASE_URL", "postgres://postgres:postgres@localhost:5432/recommendation?sslmode=disable")
	port := getEnv("RECOMMENDATION_SERVICE_PORT", "8006")

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		logger.Fatal("recommendation: db connect failed", zap.Error(err))
	}
	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		logger.Fatal("recommendation: db ping failed", zap.Error(err))
	}

	engine := internal.NewEngine(pool, logger)

	// Seed the in-memory matrix from DB on startup.
	if err := engine.LoadMatrix(ctx); err != nil {
		logger.Warn("recommendation: matrix load warning", zap.Error(err))
	}

	h := handlers.NewRecommendHandler(engine, logger)

	r := chi.NewRouter()
	r.Use(chimiddleware.Recoverer)
	r.Use(chimiddleware.RealIP)
	r.Use(sharedmw.CorrelationID)
	r.Use(sharedmw.RequestLogger(logger))

	r.Get("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"status":"ok","service":"recommendation"}`)
	})
	r.Get("/recommendations/{user_id}", h.GetRecommendations)
	r.Handle("/metrics", promhttp.Handler())

	srv := &http.Server{
		Addr:         ":" + port,
		Handler:      r,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		logger.Info("recommendation-service starting", zap.String("port", port))
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Fatal("recommendation: listen failed", zap.Error(err))
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	logger.Info("recommendation-service shutting down")
	shutCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutCtx); err != nil {
		logger.Error("recommendation: shutdown error", zap.Error(err))
	}
	logger.Info("recommendation-service stopped")
}

func getEnv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
