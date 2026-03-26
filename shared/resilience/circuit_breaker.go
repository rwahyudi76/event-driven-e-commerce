package resilience

import (
	"fmt"
	"sync"
	"time"
)

// State represents the three possible circuit breaker states.
type State int

const (
	// StateClosed — normal operation; requests flow through.
	StateClosed State = iota
	// StateOpen — circuit tripped; requests are rejected immediately.
	StateOpen
	// StateHalfOpen — probe state; a limited number of requests are allowed.
	StateHalfOpen
)

func (s State) String() string {
	switch s {
	case StateClosed:
		return "closed"
	case StateOpen:
		return "open"
	case StateHalfOpen:
		return "half-open"
	default:
		return "unknown"
	}
}

// Config holds tunable parameters for a CircuitBreaker.
type Config struct {
	// FailureThreshold is the number of consecutive failures before opening.
	FailureThreshold int
	// OpenDuration is how long the circuit stays open before moving to half-open.
	OpenDuration time.Duration
	// HalfOpenMaxRequests is the number of probe requests allowed in half-open.
	HalfOpenMaxRequests int
}

// DefaultConfig returns sensible production defaults.
func DefaultConfig() Config {
	return Config{
		FailureThreshold:    5,
		OpenDuration:        30 * time.Second,
		HalfOpenMaxRequests: 1,
	}
}

// CircuitBreaker implements the three-state circuit breaker pattern.
// It is safe for concurrent use.
type CircuitBreaker struct {
	name   string
	cfg    Config
	mu     sync.Mutex
	state  State

	// counters
	failures        int
	successes       int
	halfOpenPending int

	// timing
	openedAt time.Time
}

// NewCircuitBreaker creates a named CircuitBreaker with the given config.
// Use DefaultConfig() for production settings.
func NewCircuitBreaker(name string, cfg Config) *CircuitBreaker {
	return &CircuitBreaker{
		name:  name,
		cfg:   cfg,
		state: StateClosed,
	}
}

// Allow returns nil if the request is permitted to proceed, or an error if the
// circuit is open. Always call RecordSuccess or RecordFailure afterward.
func (cb *CircuitBreaker) Allow() error {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	switch cb.state {
	case StateClosed:
		return nil

	case StateOpen:
		if time.Since(cb.openedAt) >= cb.cfg.OpenDuration {
			cb.transition(StateHalfOpen)
			cb.halfOpenPending = 1
			return nil
		}
		return fmt.Errorf("circuit breaker %q is open", cb.name)

	case StateHalfOpen:
		if cb.halfOpenPending < cb.cfg.HalfOpenMaxRequests {
			cb.halfOpenPending++
			return nil
		}
		return fmt.Errorf("circuit breaker %q is half-open (probe slots exhausted)", cb.name)
	}

	return nil
}

// RecordSuccess records a successful call. In half-open state this closes
// the circuit; in closed state it resets the failure counter.
func (cb *CircuitBreaker) RecordSuccess() {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	switch cb.state {
	case StateHalfOpen:
		cb.successes++
		if cb.successes >= cb.cfg.HalfOpenMaxRequests {
			cb.transition(StateClosed)
		}
	case StateClosed:
		cb.failures = 0
	}
}

// RecordFailure records a failed call. In closed state it increments the
// failure counter and opens the circuit when the threshold is reached. In
// half-open state it immediately re-opens.
func (cb *CircuitBreaker) RecordFailure() {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	switch cb.state {
	case StateClosed:
		cb.failures++
		if cb.failures >= cb.cfg.FailureThreshold {
			cb.transition(StateOpen)
		}
	case StateHalfOpen:
		cb.transition(StateOpen)
	}
}

// State returns the current circuit state.
func (cb *CircuitBreaker) State() State {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	return cb.state
}

// Name returns the circuit breaker's name.
func (cb *CircuitBreaker) Name() string { return cb.name }

// transition moves to a new state and resets associated counters.
// Must be called with cb.mu held.
func (cb *CircuitBreaker) transition(next State) {
	cb.state = next
	switch next {
	case StateClosed:
		cb.failures = 0
		cb.successes = 0
		cb.halfOpenPending = 0
	case StateOpen:
		cb.openedAt = time.Now()
		cb.halfOpenPending = 0
		cb.successes = 0
	case StateHalfOpen:
		cb.successes = 0
		cb.halfOpenPending = 0
	}
}

// Registry holds a set of named circuit breakers.
type Registry struct {
	mu       sync.RWMutex
	breakers map[string]*CircuitBreaker
	cfg      Config
}

// NewRegistry returns a Registry that creates breakers with cfg on first access.
func NewRegistry(cfg Config) *Registry {
	return &Registry{
		breakers: make(map[string]*CircuitBreaker),
		cfg:      cfg,
	}
}

// Get returns the named breaker, creating it with the registry config if absent.
func (r *Registry) Get(name string) *CircuitBreaker {
	r.mu.RLock()
	cb, ok := r.breakers[name]
	r.mu.RUnlock()
	if ok {
		return cb
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if cb, ok = r.breakers[name]; ok {
		return cb
	}
	cb = NewCircuitBreaker(name, r.cfg)
	r.breakers[name] = cb
	return cb
}
