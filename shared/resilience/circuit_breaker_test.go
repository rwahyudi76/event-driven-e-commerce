package resilience

import (
	"sync"
	"testing"
	"time"
)

// testConfig returns a Config tuned for fast test execution.
func testConfig() Config {
	return Config{
		FailureThreshold:    5,
		OpenDuration:        50 * time.Millisecond, // short so tests complete quickly
		HalfOpenMaxRequests: 1,
	}
}

func TestCB_StartsClosed(t *testing.T) {
	// Arrange
	cb := NewCircuitBreaker("test-svc", testConfig())

	// Assert — new breaker must start in the closed state.
	if cb.State() != StateClosed {
		t.Errorf("expected initial state=closed, got %s", cb.State())
	}
}

func TestCB_OpensAfter5Failures(t *testing.T) {
	// Arrange
	cb := NewCircuitBreaker("test-svc", testConfig())

	// Act — record 5 consecutive failures.
	for i := 0; i < 5; i++ {
		if err := cb.Allow(); err != nil {
			t.Fatalf("Allow() failed unexpectedly at failure %d: %v", i, err)
		}
		cb.RecordFailure()
	}

	// Assert
	if cb.State() != StateOpen {
		t.Errorf("expected state=open after 5 failures, got %s", cb.State())
	}
}

func TestCB_RejectsWhenOpen(t *testing.T) {
	// Arrange — trip the breaker open.
	cb := NewCircuitBreaker("test-svc", testConfig())
	for i := 0; i < 5; i++ {
		cb.Allow() //nolint:errcheck
		cb.RecordFailure()
	}

	// Act — attempt a request while open.
	err := cb.Allow()

	// Assert — must be rejected with an error.
	if err == nil {
		t.Error("expected non-nil error when circuit is open, got nil")
	}
}

func TestCB_HalfOpenAfterDuration(t *testing.T) {
	// Arrange — open the circuit, then wait for OpenDuration to elapse.
	cb := NewCircuitBreaker("test-svc", testConfig())
	for i := 0; i < 5; i++ {
		cb.Allow() //nolint:errcheck
		cb.RecordFailure()
	}

	// Wait longer than OpenDuration (50ms).
	time.Sleep(80 * time.Millisecond)

	// Act — Allow() should now return nil (probe request permitted).
	err := cb.Allow()

	// Assert
	if err != nil {
		t.Errorf("expected nil error in half-open (probe) state, got %v", err)
	}
	if cb.State() != StateHalfOpen {
		t.Errorf("expected state=half-open after OpenDuration elapsed, got %s", cb.State())
	}
}

func TestCB_ClosesOnSuccess_InHalfOpen(t *testing.T) {
	// Arrange — get to half-open.
	cb := NewCircuitBreaker("test-svc", testConfig())
	for i := 0; i < 5; i++ {
		cb.Allow() //nolint:errcheck
		cb.RecordFailure()
	}
	time.Sleep(80 * time.Millisecond)
	cb.Allow() //nolint:errcheck — probe request; transitions to half-open

	// Act — record success in half-open.
	cb.RecordSuccess()

	// Assert — should transition back to closed.
	if cb.State() != StateClosed {
		t.Errorf("expected state=closed after success in half-open, got %s", cb.State())
	}
}

func TestCB_ReopensOnFailure_InHalfOpen(t *testing.T) {
	// Arrange — get to half-open.
	cb := NewCircuitBreaker("test-svc", testConfig())
	for i := 0; i < 5; i++ {
		cb.Allow() //nolint:errcheck
		cb.RecordFailure()
	}
	time.Sleep(80 * time.Millisecond)
	cb.Allow() //nolint:errcheck — probe request

	// Act — probe fails.
	cb.RecordFailure()

	// Assert — must re-open.
	if cb.State() != StateOpen {
		t.Errorf("expected state=open after failure in half-open, got %s", cb.State())
	}
}

func TestCB_ConcurrentAccess_Safe(t *testing.T) {
	// Arrange — exercise the breaker from many goroutines simultaneously.
	cb := NewCircuitBreaker("concurrent-svc", Config{
		FailureThreshold:    100,
		OpenDuration:        time.Second,
		HalfOpenMaxRequests: 1,
	})

	const goroutines = 50
	var wg sync.WaitGroup
	wg.Add(goroutines)

	for i := 0; i < goroutines; i++ {
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				if cb.Allow() == nil {
					if j%3 == 0 {
						cb.RecordFailure()
					} else {
						cb.RecordSuccess()
					}
				}
			}
		}()
	}

	// Act + Assert — must not panic or deadlock.
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		// Pass
	case <-time.After(5 * time.Second):
		t.Fatal("concurrent access test timed out — possible deadlock")
	}
}

func TestCB_SuccessResetsFailureCounter(t *testing.T) {
	// Arrange — record 4 failures (one short of threshold), then a success.
	cb := NewCircuitBreaker("test-svc", testConfig())
	for i := 0; i < 4; i++ {
		cb.Allow() //nolint:errcheck
		cb.RecordFailure()
	}
	cb.Allow() //nolint:errcheck
	cb.RecordSuccess()

	// Act — record 4 more failures; breaker must still be closed (counter reset).
	for i := 0; i < 4; i++ {
		cb.Allow() //nolint:errcheck
		cb.RecordFailure()
	}

	// Assert
	if cb.State() != StateClosed {
		t.Errorf("expected state=closed (failure counter reset by success), got %s", cb.State())
	}
}
