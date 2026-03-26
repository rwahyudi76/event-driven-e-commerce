package wow

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"gitlab.com/w11ga/event-driven-ecommerce/shared/resilience"
)

// ---------------------------------------------------------------------------
// Circuit Breaker
// ---------------------------------------------------------------------------

func TestCircuitBreaker_ClosedByDefault(t *testing.T) {
	cb := resilience.NewCircuitBreaker("test", resilience.DefaultConfig())
	if cb.State() != resilience.StateClosed {
		t.Fatalf("expected closed, got %s", cb.State())
	}
}

func TestCircuitBreaker_OpensAfterThreshold(t *testing.T) {
	cfg := resilience.Config{FailureThreshold: 3, OpenDuration: time.Minute, HalfOpenMaxRequests: 1}
	cb := resilience.NewCircuitBreaker("test", cfg)
	for i := 0; i < 3; i++ {
		_ = cb.Allow()
		cb.RecordFailure()
	}
	if cb.State() != resilience.StateOpen {
		t.Fatalf("expected open after 3 failures, got %s", cb.State())
	}
}

func TestCircuitBreaker_HalfOpenAfterTimeout(t *testing.T) {
	cfg := resilience.Config{FailureThreshold: 1, OpenDuration: 10 * time.Millisecond, HalfOpenMaxRequests: 1}
	cb := resilience.NewCircuitBreaker("test", cfg)
	_ = cb.Allow()
	cb.RecordFailure()

	time.Sleep(20 * time.Millisecond)

	if err := cb.Allow(); err != nil {
		t.Fatalf("expected allow in half-open, got: %v", err)
	}
	if cb.State() != resilience.StateHalfOpen {
		t.Fatalf("expected half-open, got %s", cb.State())
	}
}

func TestCircuitBreaker_ClosesAfterSuccessInHalfOpen(t *testing.T) {
	cfg := resilience.Config{FailureThreshold: 1, OpenDuration: 10 * time.Millisecond, HalfOpenMaxRequests: 1}
	cb := resilience.NewCircuitBreaker("test", cfg)
	_ = cb.Allow()
	cb.RecordFailure()
	time.Sleep(20 * time.Millisecond)
	_ = cb.Allow()
	cb.RecordSuccess()
	if cb.State() != resilience.StateClosed {
		t.Fatalf("expected closed after success in half-open, got %s", cb.State())
	}
}

// ---------------------------------------------------------------------------
// Chaos Engine
// ---------------------------------------------------------------------------

func TestChaosEngine_EnableDisable(t *testing.T) {
	ce := NewChaosEngine()

	ce.Enable(FailurePaymentTimeout, "payment", 1.0)
	rules := ce.Status()
	if len(rules) != 1 {
		t.Fatalf("expected 1 rule, got %d", len(rules))
	}

	ce.Disable(FailurePaymentTimeout, "payment")
	if len(ce.Status()) != 0 {
		t.Fatal("expected 0 rules after disable")
	}
}

func TestChaosEngine_ShouldFail_AlwaysWhenProbability1(t *testing.T) {
	ce := NewChaosEngine()
	ce.Enable(FailureStockCrash, "product", 1.0)
	if !ce.ShouldFail(FailureStockCrash, "product") {
		t.Fatal("expected fault injection at probability 1.0")
	}
}

func TestChaosEngine_ShouldFail_NeverWhenProbability0(t *testing.T) {
	ce := NewChaosEngine()
	ce.Enable(FailureStockCrash, "product", 0.0)
	if ce.ShouldFail(FailureStockCrash, "product") {
		t.Fatal("expected no fault injection at probability 0.0")
	}
}

func TestChaosEngine_EnableHandler_InvalidProbability(t *testing.T) {
	ce := NewChaosEngine()
	body := `{"failure_type":"payment_timeout","target_service":"payment","probability":1.5}`
	req := httptest.NewRequest(http.MethodPost, "/admin/chaos/enable", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	ce.EnableHandler(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rr.Code)
	}
}

func TestChaosEngine_StatusHandler(t *testing.T) {
	ce := NewChaosEngine()
	ce.Enable(FailureBrokerDelay, "order", 0.5)
	req := httptest.NewRequest(http.MethodGet, "/admin/chaos/status", nil)
	rr := httptest.NewRecorder()
	ce.StatusHandler(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	var rules []ChaosRule
	json.NewDecoder(rr.Body).Decode(&rules)
	if len(rules) != 1 {
		t.Fatalf("expected 1 rule in status, got %d", len(rules))
	}
}

// ---------------------------------------------------------------------------
// Event Store (in-memory stub — no DB required in unit tests)
// ---------------------------------------------------------------------------

func TestEventStore_AppendQueryNoOp(t *testing.T) {
	// Verify StoredEvent type can be marshalled and unmarshalled correctly.
	e := StoredEvent{
		ID:            1,
		EventID:       "evt-001",
		EventType:     "order.created",
		CorrelationID: "corr-abc",
		Payload:       json.RawMessage(`{"order_id":"ord-1"}`),
		CreatedAt:     time.Now().UTC(),
	}
	b, err := json.Marshal(e)
	if err != nil {
		t.Fatalf("marshal error: %v", err)
	}
	var decoded StoredEvent
	if err := json.Unmarshal(b, &decoded); err != nil {
		t.Fatalf("unmarshal error: %v", err)
	}
	if decoded.EventID != e.EventID {
		t.Fatalf("event_id mismatch: %s != %s", decoded.EventID, e.EventID)
	}
}

// ---------------------------------------------------------------------------
// Cost Calculator
// ---------------------------------------------------------------------------

func TestCostCalculator_RecordAndGet(t *testing.T) {
	cc := NewCostCalculator()
	cc.Record("order-1", ServiceSample{Service: "order", ProcessingMs: 100, MessageCount: 2, DBQueryCount: 3})
	cc.Record("order-1", ServiceSample{Service: "payment", ProcessingMs: 50, MessageCount: 1, DBQueryCount: 1})

	cost, ok := cc.Get("order-1")
	if !ok {
		t.Fatal("expected order-1 to be found")
	}
	if len(cost.Samples) != 2 {
		t.Fatalf("expected 2 samples, got %d", len(cost.Samples))
	}
	if cost.TotalUSD <= 0 {
		t.Fatal("expected non-zero total cost")
	}
}

func TestCostCalculator_Summary(t *testing.T) {
	cc := NewCostCalculator()
	cc.Record("o1", ServiceSample{Service: "order", ProcessingMs: 100})
	cc.Record("o2", ServiceSample{Service: "order", ProcessingMs: 200})
	s := cc.Summary()
	if s.OrderCount != 2 {
		t.Fatalf("expected 2 orders in summary, got %d", s.OrderCount)
	}
	if s.AvgComputeUSD <= 0 {
		t.Fatal("expected positive avg compute cost")
	}
}

// ---------------------------------------------------------------------------
// Consumer Lag (unit check on QueueLag struct + alert threshold)
// ---------------------------------------------------------------------------

func TestQueueLag_AlertThreshold(t *testing.T) {
	q := QueueLag{
		Queue:         "order.queue",
		MessagesReady: 150,
		Alert:         150 > lagAlertThreshold,
	}
	if !q.Alert {
		t.Fatal("expected alert when messages_ready > 100")
	}
}

func TestQueueLag_NoAlertBelowThreshold(t *testing.T) {
	q := QueueLag{
		Queue:         "payment.queue",
		MessagesReady: 50,
		Alert:         50 > lagAlertThreshold,
	}
	if q.Alert {
		t.Fatal("expected no alert when messages_ready <= 100")
	}
}

// ---------------------------------------------------------------------------
// Multi-Region Sim
// ---------------------------------------------------------------------------

func TestMultiRegionSim_ConfigureAndDelay(t *testing.T) {
	mrs := NewMultiRegionSim()
	mrs.Configure("order", "payment", 10)

	start := time.Now()
	mrs.Delay("order", "payment")
	elapsed := time.Since(start)

	if elapsed < 10*time.Millisecond {
		t.Fatalf("expected at least 10ms delay, got %v", elapsed)
	}
}

func TestMultiRegionSim_NoDelayWhenNotConfigured(t *testing.T) {
	mrs := NewMultiRegionSim()
	start := time.Now()
	mrs.Delay("order", "payment")
	if time.Since(start) > 5*time.Millisecond {
		t.Fatal("expected no delay for unconfigured link")
	}
}

func TestMultiRegionSim_RemoveByZeroLatency(t *testing.T) {
	mrs := NewMultiRegionSim()
	mrs.Configure("a", "b", 100)
	mrs.Configure("a", "b", 0) // should remove
	if len(mrs.Links()) != 0 {
		t.Fatal("expected link to be removed after latency set to 0")
	}
}

// ---------------------------------------------------------------------------
// Order Debugger
// ---------------------------------------------------------------------------

func TestOrderDebugger_RecordAndTimeline(t *testing.T) {
	od := NewOrderDebugger()
	od.Record("ord-1", "order", "order.created", map[string]string{"status": "created"}, 12)
	od.Record("ord-1", "product", "product.stock_reserved", nil, 8)

	tl, ok := od.Timeline("ord-1")
	if !ok {
		t.Fatal("expected timeline to exist")
	}
	if len(tl.Events) != 2 {
		t.Fatalf("expected 2 events, got %d", len(tl.Events))
	}
	if len(tl.Swimlanes) != 2 {
		t.Fatalf("expected 2 swimlanes, got %d", len(tl.Swimlanes))
	}
}

func TestOrderDebugger_NotFound(t *testing.T) {
	od := NewOrderDebugger()
	_, ok := od.Timeline("nonexistent")
	if ok {
		t.Fatal("expected not found for nonexistent order")
	}
}
