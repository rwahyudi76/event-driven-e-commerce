package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"

	"gitlab.com/w11ga/event-driven-ecommerce/gateway/internal/reqtrace"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/config"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/middleware"
)

func main() {
	// ---- Config & Logger --------------------------------------------------
	cfg, err := config.LoadGateway()
	if err != nil {
		fmt.Fprintf(os.Stderr, "gateway: config error: %v\n", err)
		os.Exit(1)
	}

	logger, err := middleware.NewLogger("gateway")
	if err != nil {
		fmt.Fprintf(os.Stderr, "gateway: logger init: %v\n", err)
		os.Exit(1)
	}
	defer logger.Sync() //nolint:errcheck

	// ---- Redis (for rate limiting) ----------------------------------------
	opt, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		logger.Fatal("gateway: invalid redis URL", zap.Error(err))
	}
	rdb := redis.NewClient(opt)

	// ---- Upstream reverse-proxy builders ----------------------------------
	makeProxy := func(target string) http.Handler {
		u, err := url.Parse(target)
		if err != nil {
			logger.Fatal("gateway: invalid upstream URL",
				zap.String("url", target), zap.Error(err))
		}
		proxy := httputil.NewSingleHostReverseProxy(u)
		proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
			logger.Error("proxy error",
				zap.String("upstream", target),
				zap.String("path", r.URL.Path),
				zap.Error(err),
			)
			http.Error(w, `{"error":"upstream unavailable"}`, http.StatusBadGateway)
		}
		return proxy
	}

	userProxy    := makeProxy(cfg.UserServiceURL)
	productProxy := makeProxy(cfg.ProductServiceURL)
	orderProxy   := makeProxy(cfg.OrderServiceURL)
	paymentProxy := makeProxy(cfg.PaymentServiceURL)

	// Request tracing (APM)
	traceStore := reqtrace.NewJSONFileStore(".logs/traces.jsonl")

	// ---- Router -----------------------------------------------------------
	r := chi.NewRouter()

	// Global middleware stack.
	r.Use(chimiddleware.Recoverer)
	r.Use(chimiddleware.RealIP)
	r.Use(reqtrace.Middleware(traceStore))
	r.Use(middleware.CorrelationID)
	r.Use(middleware.RequestLogger(logger))
	r.Use(middleware.CORS(middleware.DefaultCORSConfig()))
	r.Use(middleware.RateLimitMiddleware(rdb, 100, 60*time.Second))

	// Auth middleware applied to all routes except the public ones.
	publicPaths := []string{
		"/api/auth/login",
		"/api/auth/register",
		"/health",
		"/metrics",
	}
	r.Use(middleware.AuthMiddleware(cfg.JWTSecret, publicPaths...))

	// ---- Route groups -----------------------------------------------------

	// Auth & user management → user-service.
	r.Mount("/api/auth", http.StripPrefix("/api/auth", userProxy))
	r.Mount("/api/users", http.StripPrefix("/api/users", userProxy))

	// Product catalogue → product-service.
	r.Mount("/api/products", http.StripPrefix("/api/products", productProxy))

	// Orders → order-service.
	r.Mount("/api/orders", http.StripPrefix("/api/orders", orderProxy))

	// Payments → payment-service.
	r.Mount("/api/payments", http.StripPrefix("/api/payments", paymentProxy))

	// Gateway-level health check.
	r.Get("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok","service":"gateway"}`))
	})

	// Prometheus metrics endpoint.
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
		logger.Info("gateway starting", zap.String("port", cfg.Port))
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Fatal("gateway listen failed", zap.Error(err))
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	logger.Info("gateway shutting down")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		logger.Error("gateway shutdown error", zap.Error(err))
	}
	logger.Info("gateway stopped")
}
