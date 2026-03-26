package wow

import (
	"encoding/json"
	"math/rand"
	"net/http"
	"sync"
	"time"
)

// FailureType enumerates the injectable fault modes.
type FailureType string

const (
	FailurePaymentTimeout    FailureType = "payment_timeout"
	FailureStockCrash        FailureType = "stock_service_crash"
	FailureBrokerDelay       FailureType = "message_broker_delay"
)

// ChaosRule describes a single active fault injection rule.
type ChaosRule struct {
	FailureType   FailureType `json:"failure_type"`
	TargetService string      `json:"target_service"`
	Probability   float64     `json:"probability"` // 0.0–1.0
	EnabledAt     time.Time   `json:"enabled_at"`
}

// ChaosEngine holds the set of active chaos rules.
// It is safe for concurrent use.
type ChaosEngine struct {
	mu    sync.RWMutex
	rules map[string]ChaosRule // key: target_service+failure_type
}

// NewChaosEngine returns an empty, ready-to-use ChaosEngine.
func NewChaosEngine() *ChaosEngine {
	return &ChaosEngine{rules: make(map[string]ChaosRule)}
}

func ruleKey(service string, ft FailureType) string {
	return service + ":" + string(ft)
}

// Enable adds or replaces a chaos rule.
func (ce *ChaosEngine) Enable(ft FailureType, targetService string, probability float64) {
	ce.mu.Lock()
	defer ce.mu.Unlock()
	ce.rules[ruleKey(targetService, ft)] = ChaosRule{
		FailureType:   ft,
		TargetService: targetService,
		Probability:   probability,
		EnabledAt:     time.Now().UTC(),
	}
}

// Disable removes a chaos rule. If no rule matches, it is a no-op.
func (ce *ChaosEngine) Disable(ft FailureType, targetService string) {
	ce.mu.Lock()
	defer ce.mu.Unlock()
	delete(ce.rules, ruleKey(targetService, ft))
}

// ShouldFail returns true if the named fault should be injected for the given
// service, according to the configured probability.
func (ce *ChaosEngine) ShouldFail(ft FailureType, service string) bool {
	ce.mu.RLock()
	rule, ok := ce.rules[ruleKey(service, ft)]
	ce.mu.RUnlock()
	if !ok {
		return false
	}
	return rand.Float64() < rule.Probability
}

// Status returns a snapshot of all active rules.
func (ce *ChaosEngine) Status() []ChaosRule {
	ce.mu.RLock()
	defer ce.mu.RUnlock()
	out := make([]ChaosRule, 0, len(ce.rules))
	for _, r := range ce.rules {
		out = append(out, r)
	}
	return out
}

// -- HTTP handlers ----------------------------------------------------------

type enableRequest struct {
	FailureType   FailureType `json:"failure_type"`
	TargetService string      `json:"target_service"`
	Probability   float64     `json:"probability"`
}

type disableRequest struct {
	FailureType   FailureType `json:"failure_type"`
	TargetService string      `json:"target_service"`
}

// EnableHandler handles POST /admin/chaos/enable
func (ce *ChaosEngine) EnableHandler(w http.ResponseWriter, r *http.Request) {
	var req enableRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if req.Probability < 0 || req.Probability > 1 {
		http.Error(w, "probability must be between 0 and 1", http.StatusBadRequest)
		return
	}
	ce.Enable(req.FailureType, req.TargetService, req.Probability)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "enabled"})
}

// DisableHandler handles POST /admin/chaos/disable
func (ce *ChaosEngine) DisableHandler(w http.ResponseWriter, r *http.Request) {
	var req disableRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	ce.Disable(req.FailureType, req.TargetService)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "disabled"})
}

// StatusHandler handles GET /admin/chaos/status
func (ce *ChaosEngine) StatusHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(ce.Status())
}

// Middleware returns a chi-compatible middleware that injects faults for the
// named service before every request. Faults checked:
//   - payment_timeout  → 3-second sleep
//   - stock_service_crash → 503
//   - message_broker_delay → 500ms sleep
func (ce *ChaosEngine) Middleware(service string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if ce.ShouldFail(FailurePaymentTimeout, service) {
				time.Sleep(3 * time.Second)
			}
			if ce.ShouldFail(FailureStockCrash, service) {
				http.Error(w, "chaos: service crash injected", http.StatusServiceUnavailable)
				return
			}
			if ce.ShouldFail(FailureBrokerDelay, service) {
				time.Sleep(500 * time.Millisecond)
			}
			next.ServeHTTP(w, r)
		})
	}
}
