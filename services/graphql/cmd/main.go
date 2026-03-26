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
	graphqlgo "github.com/graph-gophers/graphql-go"
	"github.com/graph-gophers/graphql-go/relay"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.uber.org/zap"

	"gitlab.com/w11ga/event-driven-ecommerce/graphql/internal"
	sharedmw "gitlab.com/w11ga/event-driven-ecommerce/shared/middleware"
)

func main() {
	logger, _ := sharedmw.NewLogger("graphql-service")
	defer logger.Sync() //nolint:errcheck

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	urls := internal.ServiceURLs{
		User:    getEnv("USER_SERVICE_URL", "http://user-service:8001"),
		Product: getEnv("PRODUCT_SERVICE_URL", "http://product-service:8002"),
		Order:   getEnv("ORDER_SERVICE_URL", "http://order-service:8003"),
		Payment: getEnv("PAYMENT_SERVICE_URL", "http://payment-service:8004"),
	}

	client := internal.NewServiceClient(urls)
	resolver := internal.NewResolver(client, logger)

	schema := graphqlgo.MustParseSchema(internal.SchemaString, resolver,
		graphqlgo.UseFieldResolvers(),
	)

	port := getEnv("GRAPHQL_SERVICE_PORT", "8009")
	r := chi.NewRouter()
	r.Use(chimiddleware.Recoverer)
	r.Use(chimiddleware.RealIP)
	r.Use(sharedmw.CorrelationID)
	r.Use(sharedmw.RequestLogger(logger))

	// Inject Authorization header into context for downstream calls.
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			token := req.Header.Get("Authorization")
			reqCtx := internal.WithAuth(req.Context(), token)
			next.ServeHTTP(w, req.WithContext(reqCtx))
		})
	})

	r.Get("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"status":"ok","service":"graphql"}`)
	})

	// GraphQL endpoint — supports POST (JSON body) and GET (query param).
	r.Handle("/graphql", &relay.Handler{Schema: schema})

	// Simple GraphiQL playground served on GET /graphiql.
	r.Get("/graphiql", graphiqlHandler)

	r.Handle("/metrics", promhttp.Handler())

	srv := &http.Server{
		Addr:         ":" + port,
		Handler:      r,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		logger.Info("graphql-service starting", zap.String("port", port))
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Fatal("graphql: listen failed", zap.Error(err))
		}
	}()

	<-ctx.Done()
	logger.Info("graphql-service shutting down")
	shutCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutCtx); err != nil {
		logger.Error("graphql: shutdown error", zap.Error(err))
	}
	logger.Info("graphql-service stopped")
}

// graphiqlHandler returns a minimal GraphiQL HTML page.
func graphiqlHandler(w http.ResponseWriter, r *http.Request) {
	_ = r
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, `<!DOCTYPE html>
<html>
<head>
  <title>GraphiQL — Event-Driven Ecommerce</title>
  <link rel="stylesheet" href="https://unpkg.com/graphiql/graphiql.min.css" />
</head>
<body style="margin:0">
  <div id="graphiql" style="height:100vh"></div>
  <script crossorigin src="https://unpkg.com/react/umd/react.production.min.js"></script>
  <script crossorigin src="https://unpkg.com/react-dom/umd/react-dom.production.min.js"></script>
  <script crossorigin src="https://unpkg.com/graphiql/graphiql.min.js"></script>
  <script>
    const fetcher = GraphiQL.createFetcher({ url: '/graphql' });
    ReactDOM.render(React.createElement(GraphiQL, { fetcher }), document.getElementById('graphiql'));
  </script>
</body>
</html>`)
}

// writeJSON is a small helper used only in this file.
func writeJSON(w http.ResponseWriter, code int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(body)
}

func getEnv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
