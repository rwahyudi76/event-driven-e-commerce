package lifecycle

import (
	"context"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"go.uber.org/zap"
)

const (
	// DrainTimeout is the maximum time to wait for in-flight work to complete.
	DrainTimeout = 30 * time.Second
)

// Closer is satisfied by any resource with a Close() method
// (e.g. broker.Client, *pgxpool.Pool, *redis.Client).
type Closer interface {
	Close()
}

// Manager orchestrates graceful shutdown across HTTP, RabbitMQ consumers,
// and infrastructure connections.
type Manager struct {
	mu       sync.Mutex
	draining bool
	closers  []Closer
	wg       sync.WaitGroup
	logger   *zap.Logger
}

// New returns a shutdown Manager.
func New(logger *zap.Logger) *Manager {
	return &Manager{logger: logger}
}

// Register adds a Closer that will be called during shutdown.
// Order matters: register in reverse dependency order
// (HTTP server first, DB/Redis/broker last).
func (m *Manager) Register(c Closer) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closers = append(m.closers, c)
}

// Track wraps a goroutine so the Manager knows when all in-flight work is done.
// Use it around each RabbitMQ message handler goroutine.
//
//	m.Track(func() { processMessage(msg) })
func (m *Manager) Track(fn func()) {
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		fn()
	}()
}

// IsDraining returns true after a SIGTERM/SIGINT is received. Use this in
// consumer loops to stop accepting new messages.
func (m *Manager) IsDraining() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.draining
}

// HealthStatus returns 200 normally and 503 during drain, so load-balancers
// can stop routing traffic before connections are closed.
func (m *Manager) HealthStatus() int {
	if m.IsDraining() {
		return http.StatusServiceUnavailable
	}
	return http.StatusOK
}

// Wait blocks until SIGTERM or SIGINT is received, then performs a graceful
// shutdown:
//  1. Signals drain to stop new HTTP and RabbitMQ work.
//  2. Calls http.Server.Shutdown (if provided) to drain in-flight HTTP requests.
//  3. Waits up to DrainTimeout for tracked goroutines to finish.
//  4. Closes all registered Closers in LIFO order.
func (m *Manager) Wait(server *http.Server) {
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGTERM, syscall.SIGINT)

	sig := <-quit
	m.logger.Info("shutdown signal received", zap.String("signal", sig.String()))

	// Mark as draining — health checks will return 503 now.
	m.mu.Lock()
	m.draining = true
	m.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), DrainTimeout)
	defer cancel()

	// 1. Stop accepting new HTTP requests.
	if server != nil {
		m.logger.Info("shutdown: draining HTTP server")
		if err := server.Shutdown(ctx); err != nil {
			m.logger.Error("shutdown: HTTP server shutdown error", zap.Error(err))
		}
	}

	// 2. Wait for in-flight tracked work to complete.
	done := make(chan struct{})
	go func() {
		m.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		m.logger.Info("shutdown: all in-flight work completed")
	case <-ctx.Done():
		m.logger.Warn("shutdown: drain timeout exceeded — forcing close")
	}

	// 3. Close registered resources in LIFO order.
	m.mu.Lock()
	closers := make([]Closer, len(m.closers))
	copy(closers, m.closers)
	m.mu.Unlock()

	for i := len(closers) - 1; i >= 0; i-- {
		closers[i].Close()
	}

	m.logger.Info("shutdown: complete")
}

// closerFunc adapts a plain func() into the Closer interface.
type closerFunc struct{ fn func() }

func (c closerFunc) Close() { c.fn() }

// RegisterFunc is a convenience wrapper that registers a plain function as a Closer.
func (m *Manager) RegisterFunc(fn func()) {
	m.Register(closerFunc{fn: fn})
}
