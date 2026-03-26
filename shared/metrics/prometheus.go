package metrics

import (
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Metrics holds all Prometheus instruments for an e-commerce service.
type Metrics struct {
	RequestsTotal  *prometheus.CounterVec
	RequestDuration *prometheus.HistogramVec
	ActiveSagas    prometheus.Gauge
	QueueDepth     *prometheus.GaugeVec
	CacheHits      *prometheus.CounterVec
	CacheMisses    *prometheus.CounterVec
}

// New registers and returns a Metrics instance scoped to serviceName.
// All metrics carry a "service" label pre-set to serviceName.
func New(serviceName string) *Metrics {
	constLabels := prometheus.Labels{"service": serviceName}

	m := &Metrics{
		RequestsTotal: promauto.NewCounterVec(
			prometheus.CounterOpts{
				Name:        "http_requests_total",
				Help:        "Total HTTP requests processed, partitioned by method, path, and status code.",
				ConstLabels: constLabels,
			},
			[]string{"method", "path", "status"},
		),

		RequestDuration: promauto.NewHistogramVec(
			prometheus.HistogramOpts{
				Name:        "http_request_duration_seconds",
				Help:        "HTTP request latency histogram.",
				ConstLabels: constLabels,
				Buckets:     prometheus.DefBuckets,
			},
			[]string{"method", "path"},
		),

		ActiveSagas: promauto.NewGauge(
			prometheus.GaugeOpts{
				Name:        "saga_active_total",
				Help:        "Number of currently in-flight saga orchestrations.",
				ConstLabels: constLabels,
			},
		),

		QueueDepth: promauto.NewGaugeVec(
			prometheus.GaugeOpts{
				Name:        "rabbitmq_queue_depth",
				Help:        "Approximate number of messages waiting in a RabbitMQ queue.",
				ConstLabels: constLabels,
			},
			[]string{"queue"},
		),

		CacheHits: promauto.NewCounterVec(
			prometheus.CounterOpts{
				Name:        "cache_hits_total",
				Help:        "Total cache hit events.",
				ConstLabels: constLabels,
			},
			[]string{"cache"},
		),

		CacheMisses: promauto.NewCounterVec(
			prometheus.CounterOpts{
				Name:        "cache_misses_total",
				Help:        "Total cache miss events.",
				ConstLabels: constLabels,
			},
			[]string{"cache"},
		),
	}

	return m
}

// Handler returns the Prometheus HTTP handler for the /metrics endpoint.
func Handler() http.Handler {
	return promhttp.Handler()
}

// ----- Convenience helpers --------------------------------------------------

// SagaStarted increments the active saga gauge.
func (m *Metrics) SagaStarted() { m.ActiveSagas.Inc() }

// SagaFinished decrements the active saga gauge.
func (m *Metrics) SagaFinished() { m.ActiveSagas.Dec() }

// SetQueueDepth sets the queue depth gauge for the named queue.
func (m *Metrics) SetQueueDepth(queue string, depth float64) {
	m.QueueDepth.WithLabelValues(queue).Set(depth)
}

// RecordCacheHit increments cache hit counter for the named cache.
func (m *Metrics) RecordCacheHit(cache string) { m.CacheHits.WithLabelValues(cache).Inc() }

// RecordCacheMiss increments cache miss counter for the named cache.
func (m *Metrics) RecordCacheMiss(cache string) { m.CacheMisses.WithLabelValues(cache).Inc() }

// ----- HTTP Middleware -------------------------------------------------------

// responseWriter wraps http.ResponseWriter to capture the status code.
type responseWriter struct {
	http.ResponseWriter
	statusCode int
}

func newResponseWriter(w http.ResponseWriter) *responseWriter {
	return &responseWriter{ResponseWriter: w, statusCode: http.StatusOK}
}

func (rw *responseWriter) WriteHeader(code int) {
	rw.statusCode = code
	rw.ResponseWriter.WriteHeader(code)
}

// Middleware returns an http.Handler middleware that auto-records
// RequestsTotal and RequestDuration for every request.
func (m *Metrics) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rw := newResponseWriter(w)

		next.ServeHTTP(rw, r)

		duration := time.Since(start).Seconds()
		path := r.URL.Path
		method := r.Method
		status := strconv.Itoa(rw.statusCode)

		m.RequestsTotal.WithLabelValues(method, path, status).Inc()
		m.RequestDuration.WithLabelValues(method, path).Observe(duration)
	})
}
