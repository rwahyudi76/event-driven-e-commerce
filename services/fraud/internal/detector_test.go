package internal_test

import (
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// In-memory fake Detector that replicates the rule engine without Postgres/Redis.
// ---------------------------------------------------------------------------

// riskFlag mirrors internal.RiskFlag.
type riskFlag string

const (
	flagVelocity       riskFlag = "high_order_velocity"
	flagHighAmount     riskFlag = "amount_exceeds_avg_3x"
	flagAddressMismatch riskFlag = "shipping_address_mismatch"
	flagNewCardHighAmt  riskFlag = "new_card_high_amount"
)

// fraudResult mirrors internal.FraudResult.
type fraudResult struct {
	OrderID  string
	UserID   string
	Score    int
	Flagged  bool
	Flags    []riskFlag
}

// orderInput mirrors internal.OrderInput.
type orderInput struct {
	OrderID         string
	UserID          string
	Amount          float64
	ShippingAddress string
	CardAdded       time.Time // zero value = existing card
}

// fakeDetector holds in-memory state and implements the same scoring rules
// as the real Detector (velocity, amount anomaly, address mismatch, new card).
type fakeDetector struct {
	// velocity: order count per user in the last 5 minutes.
	velocity       map[string]int
	// avgAmount: historical average order amount per user.
	avgAmount      map[string]float64
	// profileAddr: registered shipping address per user.
	profileAddr    map[string]string
	// evaluated: idempotency key — orderID → result.
	evaluated      map[string]*fraudResult
}

func newFakeDetector() *fakeDetector {
	return &fakeDetector{
		velocity:    make(map[string]int),
		avgAmount:   make(map[string]float64),
		profileAddr: make(map[string]string),
		evaluated:   make(map[string]*fraudResult),
	}
}

func (d *fakeDetector) setProfileAddr(userID, addr string) { d.profileAddr[userID] = addr }
func (d *fakeDetector) setAvgAmount(userID string, avg float64) { d.avgAmount[userID] = avg }

// evaluate runs the four fraud rules and returns a scored result.
func (d *fakeDetector) evaluate(o orderInput) *fraudResult {
	var flags []riskFlag
	score := 0

	// Rule 1: velocity.
	d.velocity[o.UserID]++
	if d.velocity[o.UserID] > 3 {
		flags = append(flags, flagVelocity)
		score += 30
	}

	// Rule 2: amount exceeds 3× historical average.
	avg := d.avgAmount[o.UserID]
	if avg > 0 && o.Amount > avg*3 {
		flags = append(flags, flagHighAmount)
		score += 25
	}

	// Rule 3: shipping address differs from profile.
	prof := d.profileAddr[o.UserID]
	if prof != "" && prof != o.ShippingAddress {
		flags = append(flags, flagAddressMismatch)
		score += 20
	}

	// Rule 4: new card (added within 24 h) + high amount.
	newCard := !o.CardAdded.IsZero() && time.Since(o.CardAdded) < 24*time.Hour
	if newCard && o.Amount > 500 {
		flags = append(flags, flagNewCardHighAmt)
		score += 25
	}

	if score > 100 {
		score = 100
	}

	result := &fraudResult{
		OrderID: o.OrderID,
		UserID:  o.UserID,
		Score:   score,
		Flagged: score >= 70,
		Flags:   flags,
	}
	d.evaluated[o.OrderID] = result
	return result
}

func hasFlag(flags []riskFlag, f riskFlag) bool {
	for _, fl := range flags {
		if fl == f {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestNormalOrder_LowScore(t *testing.T) {
	// Arrange
	d := newFakeDetector()
	d.setAvgAmount("user-1", 100.0)
	d.setProfileAddr("user-1", "123 Main St")

	// Act
	result := d.evaluate(orderInput{
		OrderID:         "order-low",
		UserID:          "user-1",
		Amount:          90.0, // below 3× avg
		ShippingAddress: "123 Main St",
	})

	// Assert
	if result.Flagged {
		t.Errorf("expected normal order not to be flagged, score=%d flags=%v", result.Score, result.Flags)
	}
	if result.Score >= 70 {
		t.Errorf("expected score < 70, got %d", result.Score)
	}
}

func TestVelocity_4OrdersIn5Min_Flagged(t *testing.T) {
	// Arrange
	d := newFakeDetector()

	// Act — submit 4 orders for the same user (threshold is > 3).
	var last *fraudResult
	for i := 0; i < 4; i++ {
		last = d.evaluate(orderInput{
			OrderID: "order-vel-" + string(rune('0'+i)),
			UserID:  "user-vel",
			Amount:  50.0,
		})
	}

	// Assert — the 4th order must trigger the velocity flag.
	if !hasFlag(last.Flags, flagVelocity) {
		t.Errorf("expected velocity flag on 4th order, flags=%v", last.Flags)
	}
	if !last.Flagged {
		t.Errorf("expected order to be flagged, score=%d", last.Score)
	}
}

func TestAmountAnomaly_5xAverage_Flagged(t *testing.T) {
	// Arrange
	d := newFakeDetector()
	d.setAvgAmount("user-amt", 100.0)

	// Act — 5× average triggers the rule (threshold is > 3×).
	result := d.evaluate(orderInput{
		OrderID: "order-amt",
		UserID:  "user-amt",
		Amount:  500.0,
	})

	// Assert
	if !hasFlag(result.Flags, flagHighAmount) {
		t.Errorf("expected high-amount flag, flags=%v", result.Flags)
	}
}

func TestAddressMismatch_Flagged(t *testing.T) {
	// Arrange
	d := newFakeDetector()
	d.setProfileAddr("user-addr", "456 Oak Ave")

	// Act
	result := d.evaluate(orderInput{
		OrderID:         "order-addr",
		UserID:          "user-addr",
		Amount:          80.0,
		ShippingAddress: "789 Pine Rd", // different from profile
	})

	// Assert
	if !hasFlag(result.Flags, flagAddressMismatch) {
		t.Errorf("expected address mismatch flag, flags=%v", result.Flags)
	}
}

func TestNewCardHighAmount_Flagged(t *testing.T) {
	// Arrange
	d := newFakeDetector()

	// Act — new card added 1 hour ago + order over $500.
	result := d.evaluate(orderInput{
		OrderID:   "order-card",
		UserID:    "user-card",
		Amount:    750.0,
		CardAdded: time.Now().Add(-1 * time.Hour),
	})

	// Assert
	if !hasFlag(result.Flags, flagNewCardHighAmt) {
		t.Errorf("expected new-card-high-amount flag, flags=%v", result.Flags)
	}
}

func TestAllFlags_MaxScore(t *testing.T) {
	// Arrange — set up all four conditions simultaneously.
	d := newFakeDetector()
	d.setAvgAmount("user-all", 100.0)
	d.setProfileAddr("user-all", "123 Home St")

	// Trigger velocity first.
	for i := 0; i < 3; i++ {
		d.evaluate(orderInput{
			OrderID: "order-setup-" + string(rune('0'+i)),
			UserID:  "user-all",
			Amount:  50.0,
		})
	}

	// Act — 4th order with all anomalies.
	result := d.evaluate(orderInput{
		OrderID:         "order-all-flags",
		UserID:          "user-all",
		Amount:          600.0,                    // > 3× avg=100 AND > 500
		ShippingAddress: "999 Other Blvd",         // mismatches profile
		CardAdded:       time.Now().Add(-2 * time.Hour), // new card
	})

	// Assert — all four flags present, score capped at 100.
	if !hasFlag(result.Flags, flagVelocity) {
		t.Error("expected velocity flag")
	}
	if !hasFlag(result.Flags, flagHighAmount) {
		t.Error("expected high-amount flag")
	}
	if !hasFlag(result.Flags, flagAddressMismatch) {
		t.Error("expected address mismatch flag")
	}
	if !hasFlag(result.Flags, flagNewCardHighAmt) {
		t.Error("expected new-card-high-amount flag")
	}
	if result.Score > 100 {
		t.Errorf("score must be capped at 100, got %d", result.Score)
	}
	if !result.Flagged {
		t.Error("expected order to be flagged when all risk rules fire")
	}
}

func TestFirstTimeUser_BasicChecks(t *testing.T) {
	// Arrange — brand-new user with no history.
	d := newFakeDetector()

	// Act — first order, low amount, no anomalies.
	result := d.evaluate(orderInput{
		OrderID: "order-new",
		UserID:  "user-new",
		Amount:  30.0,
	})

	// Assert — no flags expected because avg is 0 and no velocity yet.
	if result.Flagged {
		t.Errorf("first-time user's normal order should not be flagged, score=%d flags=%v",
			result.Score, result.Flags)
	}
}

func TestZeroAmount(t *testing.T) {
	// Arrange
	d := newFakeDetector()
	d.setAvgAmount("user-zero", 100.0)

	// Act — a zero-amount order should not trigger the amount rule.
	result := d.evaluate(orderInput{
		OrderID: "order-zero",
		UserID:  "user-zero",
		Amount:  0.0,
	})

	// Assert — high-amount flag must NOT fire for zero.
	if hasFlag(result.Flags, flagHighAmount) {
		t.Error("expected no high-amount flag for zero-amount order")
	}
}

func TestNegativeAmount(t *testing.T) {
	// Arrange
	d := newFakeDetector()
	d.setAvgAmount("user-neg", 100.0)

	// Act — negative amounts (refunds / errors) must not trigger amount rule.
	result := d.evaluate(orderInput{
		OrderID: "order-neg",
		UserID:  "user-neg",
		Amount:  -50.0,
	})

	// Assert
	if hasFlag(result.Flags, flagHighAmount) {
		t.Error("negative amount should not trigger high-amount flag")
	}
	if result.Score < 0 {
		t.Errorf("score must not be negative, got %d", result.Score)
	}
}
