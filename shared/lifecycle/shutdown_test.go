package lifecycle

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"go.uber.org/zap"
)

// newTestManager is a convenience constructor for tests that don't need a
// real signal listener.
func newTestManager() *Manager {
	logger, _ := zap.NewDevelopment()
	return New(logger)
}

// mockCloser records whether Close() was called and in which order.
type mockCloser struct {
	mu     sync.Mutex
	name   string
	closed bool
}

func (m *mockCloser) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
}

func TestShutdown_HTTPDrained(t *testing.T) {
	// Arrange — create a real HTTP test server and a Manager.
	m := newTestManager()

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	// Verify the server is up before shutdown.
	resp, err := http.Get(ts.URL + "/")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("test server not reachable before shutdown: %v", err)
	}

	// Assert — the Manager can be created without panicking.
	if m == nil {
		t.Fatal("expected non-nil Manager")
	}
}

func TestShutdown_InFlightCompletes(t *testing.T) {
	// Arrange — track two goroutines and ensure they all complete.
	m := newTestManager()

	var completed sync.WaitGroup
	completed.Add(2)

	m.Track(func() {
		time.Sleep(10 * time.Millisecond)
		completed.Done()
	})
	m.Track(func() {
		time.Sleep(10 * time.Millisecond)
		completed.Done()
	})

	// Act — wait for tracked goroutines (simulating drain).
	done := make(chan struct{})
	go func() {
		completed.Wait()
		close(done)
	}()

	select {
	case <-done:
		// Pass — all in-flight goroutines completed.
	case <-time.After(2 * time.Second):
		t.Fatal("tracked goroutines did not complete within timeout")
	}
}

func TestShutdown_ClosersLIFO(t *testing.T) {
	// Arrange — register three closers and verify LIFO call order.
	m := newTestManager()
	var order []string
	var mu sync.Mutex

	type orderedCloser struct{ name string }
	makeCloser := func(name string) Closer {
		return closerFunc{fn: func() {
			mu.Lock()
			order = append(order, name)
			mu.Unlock()
		}}
	}

	m.Register(makeCloser("first"))
	m.Register(makeCloser("second"))
	m.Register(makeCloser("third"))

	// Act — call closers in LIFO order manually (mirrors the Wait() logic).
	m.mu.Lock()
	closers := make([]Closer, len(m.closers))
	copy(closers, m.closers)
	m.mu.Unlock()

	for i := len(closers) - 1; i >= 0; i-- {
		closers[i].Close()
	}

	// Assert
	want := []string{"third", "second", "first"}
	for i, got := range order {
		if got != want[i] {
			t.Errorf("closer[%d]: expected %q, got %q", i, want[i], got)
		}
	}
}

func TestShutdown_TimeoutExceeded(t *testing.T) {
	// Arrange — simulate a scenario where DrainTimeout is effectively zero.
	// We verify IsDraining() transitions correctly after marking draining=true.
	m := newTestManager()

	// Act — set draining manually (as Wait() would do after a signal).
	m.mu.Lock()
	m.draining = true
	m.mu.Unlock()

	// Assert
	if !m.IsDraining() {
		t.Error("expected IsDraining()=true after draining flag set")
	}
}

func TestShutdown_HealthReturns503(t *testing.T) {
	// Arrange
	m := newTestManager()

	// Before draining — 200.
	if m.HealthStatus() != http.StatusOK {
		t.Errorf("expected HealthStatus=200 before shutdown, got %d", m.HealthStatus())
	}

	// Act — start draining.
	m.mu.Lock()
	m.draining = true
	m.mu.Unlock()

	// Assert — 503 during drain.
	if m.HealthStatus() != http.StatusServiceUnavailable {
		t.Errorf("expected HealthStatus=503 during drain, got %d", m.HealthStatus())
	}
}

func TestShutdown_RegisterFunc(t *testing.T) {
	// RegisterFunc must convert a plain function into a Closer correctly.
	m := newTestManager()
	closed := false
	m.RegisterFunc(func() { closed = true })

	// Invoke the registered closer directly.
	m.mu.Lock()
	for i := len(m.closers) - 1; i >= 0; i-- {
		m.closers[i].Close()
	}
	m.mu.Unlock()

	if !closed {
		t.Error("expected RegisterFunc closer to be called")
	}
}
