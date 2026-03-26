package resilience

import (
	"context"
	"testing"
	"time"

	"go.uber.org/zap"

	"gitlab.com/w11ga/event-driven-ecommerce/shared/events"
)

// noopPublisher satisfies the Publisher interface without side effects.
type noopPublisher struct{}

func (n *noopPublisher) Publish(_ context.Context, _ events.Event, _ string) error { return nil }

// newTestHealer returns a SelfHealer with tight thresholds suitable for testing.
func newTestHealer() *SelfHealer {
	cfg := SelfHealerConfig{
		MaxErrorRate:  0.05,  // 5 %
		MaxLatencyP99: 2000,  // 2000 ms
		MaxQueueDepth: 1000,
	}
	logger, _ := zap.NewDevelopment()
	return NewSelfHealer("test-service", cfg, &noopPublisher{}, logger)
}

func TestHealthScore_AllGood_100(t *testing.T) {
	// Arrange — no errors, low latency, empty queue.
	h := newTestHealer()

	// Act
	h.Update(0.0, 50.0, 0)

	// Assert — score must be at maximum (or very close).
	score := h.Score()
	if score < 95 {
		t.Errorf("expected score >= 95 when all metrics are ideal, got %d", score)
	}
	if !h.IsHealthy() {
		t.Error("expected IsHealthy()=true for ideal metrics")
	}
}

func TestHealthScore_50PercentErrors_Low(t *testing.T) {
	// Arrange — 50% error rate massively exceeds the 5% threshold.
	h := newTestHealer()

	// Act
	h.Update(0.50, 100.0, 0)

	// Assert — score must be well below ScoreDegraded (50).
	score := h.Score()
	if score >= ScoreDegraded {
		t.Errorf("expected score < %d for 50%% error rate, got %d", ScoreDegraded, score)
	}
}

func TestHealthScore_HighLatency_Drops(t *testing.T) {
	// Arrange — p99 latency at 100% of max threshold (2000ms).
	h := newTestHealer()

	// Act
	h.Update(0.0, 2000.0, 0)

	// Assert — score must drop noticeably below 100.
	score := h.Score()
	if score >= 95 {
		t.Errorf("expected score < 95 for max-threshold latency, got %d", score)
	}
}

func TestLoadShedding_Below50(t *testing.T) {
	// Arrange — push error rate far beyond threshold to trigger shedding.
	h := newTestHealer()

	// Act — extreme error rate → score drops below ScoreDegraded.
	h.Update(1.0, 0.0, 0) // 100% error rate

	// Give the goroutine that calls publishAlert a moment to run.
	time.Sleep(10 * time.Millisecond)

	// Assert
	if !h.IsShedding() {
		t.Errorf("expected IsShedding()=true when score < %d", ScoreDegraded)
	}
}

func TestRecovery_Above80(t *testing.T) {
	// Arrange — first degrade, then recover.
	h := newTestHealer()

	// Degrade: 100% error rate → shedding.
	h.Update(1.0, 0.0, 0)
	time.Sleep(10 * time.Millisecond)
	if !h.IsShedding() {
		t.Skip("load shedding did not activate — skipping recovery test")
	}

	// Act — recover: zero errors, low latency.
	h.Update(0.0, 10.0, 0)
	time.Sleep(10 * time.Millisecond)

	// Assert — score must be >= ScoreHealthy and shedding flag cleared.
	score := h.Score()
	if score < ScoreHealthy {
		t.Errorf("expected score >= %d after recovery, got %d", ScoreHealthy, score)
	}
	if h.IsShedding() {
		t.Error("expected IsShedding()=false after recovery, still shedding")
	}
}

func TestHealthScore_QueueDepth_Contributes(t *testing.T) {
	// Arrange — queue depth at max (1000) with otherwise healthy metrics.
	h := newTestHealer()

	// Act
	h.Update(0.0, 0.0, 1000)

	// Assert — score must be reduced from 100 by the queue weight (0.2).
	score := h.Score()
	// Expected penalty contribution: 1.0 * 0.2 * 100 = 20 points → score ≈ 80.
	if score > 85 {
		t.Errorf("expected score reduced by queue depth penalty, got %d", score)
	}
}

func TestSelfHealer_InitialScore_100(t *testing.T) {
	// A freshly created SelfHealer starts at 100.
	h := newTestHealer()
	if h.Score() != 100 {
		t.Errorf("expected initial score=100, got %d", h.Score())
	}
}
