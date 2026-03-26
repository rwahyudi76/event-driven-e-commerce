package resilience

import (
	"context"
	"sync"
	"time"

	"go.uber.org/zap"

	"gitlab.com/w11ga/event-driven-ecommerce/shared/events"
)

const (
	// ScoreHealthy is the minimum score considered fully healthy.
	ScoreHealthy = 80
	// ScoreDegraded triggers load shedding below this threshold.
	ScoreDegraded = 50

	// weightErrorRate contributes this fraction to the health score penalty.
	weightErrorRate = 0.5
	// weightLatency contributes this fraction.
	weightLatency = 0.3
	// weightQueueDepth contributes this fraction.
	weightQueueDepth = 0.2
)

// Publisher is satisfied by broker.Client — used to emit health alerts.
type Publisher interface {
	Publish(ctx context.Context, e events.Event, routingKey string) error
}

// SelfHealer tracks a composite health score for a service and can automatically
// shed load when the score drops below ScoreDegraded.
type SelfHealer struct {
	mu          sync.RWMutex
	serviceName string
	score       int // 0–100

	// Raw inputs (updated by callers)
	errorRate  float64 // 0.0–1.0
	latencyP99 float64 // milliseconds
	queueDepth int

	// Thresholds
	maxErrorRate  float64 // e.g. 0.05 → 5 %
	maxLatencyP99 float64 // e.g. 2000 ms
	maxQueueDepth int     // e.g. 1000

	// Load-shedding state
	shedding bool

	publisher Publisher
	logger    *zap.Logger
}

// SelfHealerConfig holds tunable thresholds.
type SelfHealerConfig struct {
	MaxErrorRate  float64 // fraction, 0–1
	MaxLatencyP99 float64 // milliseconds
	MaxQueueDepth int
}

// DefaultSelfHealerConfig returns sensible defaults.
func DefaultSelfHealerConfig() SelfHealerConfig {
	return SelfHealerConfig{
		MaxErrorRate:  0.05,
		MaxLatencyP99: 2000,
		MaxQueueDepth: 1000,
	}
}

// NewSelfHealer creates a SelfHealer that publishes alerts via publisher when
// health degrades below ScoreDegraded.
func NewSelfHealer(serviceName string, cfg SelfHealerConfig, pub Publisher, logger *zap.Logger) *SelfHealer {
	return &SelfHealer{
		serviceName:   serviceName,
		score:         100,
		maxErrorRate:  cfg.MaxErrorRate,
		maxLatencyP99: cfg.MaxLatencyP99,
		maxQueueDepth: cfg.MaxQueueDepth,
		publisher:     pub,
		logger:        logger,
	}
}

// Update refreshes the raw health inputs and recomputes the composite score.
// Call this on every metrics tick (e.g. every 15 seconds from your metrics loop).
func (s *SelfHealer) Update(errorRate, latencyP99 float64, queueDepth int) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.errorRate = errorRate
	s.latencyP99 = latencyP99
	s.queueDepth = queueDepth

	prev := s.score
	s.score = s.compute()

	s.logger.Debug("selfheal: score updated",
		zap.String("service", s.serviceName),
		zap.Int("score", s.score),
		zap.Float64("error_rate", errorRate),
		zap.Float64("latency_p99_ms", latencyP99),
		zap.Int("queue_depth", queueDepth),
	)

	// Transition into load-shedding mode.
	if s.score < ScoreDegraded && !s.shedding {
		s.shedding = true
		s.logger.Warn("selfheal: entering load-shedding mode",
			zap.String("service", s.serviceName),
			zap.Int("score", s.score),
		)
		go s.publishAlert("service.health.degraded", s.score)
	}

	// Recovery detection.
	if s.shedding && s.score >= ScoreHealthy {
		s.shedding = false
		s.logger.Info("selfheal: recovered — exiting load-shedding mode",
			zap.String("service", s.serviceName),
			zap.Int("score", s.score),
		)
		go s.publishAlert("service.health.recovered", s.score)
	}

	_ = prev // retained for future trend analysis
}

// IsHealthy returns true when the current score is at or above ScoreHealthy.
func (s *SelfHealer) IsHealthy() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.score >= ScoreHealthy
}

// IsShedding returns true when load shedding is active (score < ScoreDegraded).
func (s *SelfHealer) IsShedding() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.shedding
}

// Score returns the current composite health score (0–100).
func (s *SelfHealer) Score() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.score
}

// compute derives a 0–100 score from the raw inputs.
// Must be called with s.mu held.
func (s *SelfHealer) compute() int {
	// Penalty per dimension (0 = no penalty, 1 = max penalty).
	errPenalty := clamp01(s.errorRate / s.maxErrorRate)
	latPenalty := clamp01(s.latencyP99 / s.maxLatencyP99)
	qPenalty := clamp01(float64(s.queueDepth) / float64(s.maxQueueDepth))

	// Weighted aggregate penalty.
	penalty := errPenalty*weightErrorRate +
		latPenalty*weightLatency +
		qPenalty*weightQueueDepth

	score := int(100 * (1 - penalty))
	if score < 0 {
		score = 0
	}
	if score > 100 {
		score = 100
	}
	return score
}

// publishAlert fires-and-forgets a health alert event to the broker.
func (s *SelfHealer) publishAlert(eventType string, score int) {
	if s.publisher == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	payload := map[string]interface{}{
		"service": s.serviceName,
		"score":   score,
		"ts":      time.Now().UTC(),
	}
	ev := events.NewEvent(eventType, "", payload)
	if err := s.publisher.Publish(ctx, ev, eventType); err != nil {
		s.logger.Error("selfheal: failed to publish alert",
			zap.String("event_type", eventType),
			zap.Error(err),
		)
	}
}

// clamp01 ensures a value stays within [0, 1].
func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
