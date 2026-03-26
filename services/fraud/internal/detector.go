package internal

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

// RiskFlag is a named signal that contributed to a fraud score.
type RiskFlag string

const (
	FlagVelocity        RiskFlag = "high_order_velocity"      // > 3 orders in 5 min
	FlagHighAmount      RiskFlag = "amount_exceeds_avg_3x"    // amount > avg * 3
	FlagAddressMismatch RiskFlag = "shipping_address_mismatch" // different from profile
	FlagNewCardHighAmt  RiskFlag = "new_card_high_amount"     // new card + high amount
)

// FraudResult holds the outcome of a fraud evaluation for one order.
type FraudResult struct {
	OrderID   string     `json:"order_id"`
	UserID    string     `json:"user_id"`
	Score     int        `json:"score"`      // 0–100; >= 70 = flagged
	Flagged   bool       `json:"flagged"`
	Flags     []RiskFlag `json:"flags"`
	EvaluatedAt time.Time `json:"evaluated_at"`
}

// OrderInput carries the information extracted from an order.created event
// that the detector needs to run its rules.
type OrderInput struct {
	OrderID         string
	UserID          string
	Amount          float64
	ShippingAddress string
	CardLast4       string
	CardAdded       time.Time // zero means unknown / existing card
}

// Detector runs rule-based fraud checks and stores results in PostgreSQL.
type Detector struct {
	db    *pgxpool.Pool
	redis *redis.Client
	log   *zap.Logger
}

// NewDetector creates a new Detector.
func NewDetector(db *pgxpool.Pool, rdb *redis.Client, log *zap.Logger) *Detector {
	return &Detector{db: db, redis: rdb, log: log}
}

// Evaluate runs all fraud rules against the given order and returns a result.
// The result is persisted to the fraud_results table.
func (d *Detector) Evaluate(ctx context.Context, order OrderInput) (*FraudResult, error) {
	var flags []RiskFlag
	score := 0

	// Rule 1: velocity — more than 3 orders in the last 5 minutes.
	velocityKey := fmt.Sprintf("fraud:velocity:%s", order.UserID)
	count, err := d.redis.Incr(ctx, velocityKey).Result()
	if err != nil {
		d.log.Warn("fraud: redis incr failed", zap.Error(err))
	} else {
		if count == 1 {
			d.redis.Expire(ctx, velocityKey, 5*time.Minute) //nolint:errcheck
		}
		if count > 3 {
			flags = append(flags, FlagVelocity)
			score += 30
		}
	}

	// Rule 2: amount exceeds 3× the user's historical average.
	var avgAmount float64
	err = d.db.QueryRow(ctx,
		`SELECT COALESCE(AVG(amount), 0) FROM fraud_order_history WHERE user_id = $1`,
		order.UserID,
	).Scan(&avgAmount)
	if err != nil {
		d.log.Warn("fraud: avg query failed", zap.Error(err))
	} else if avgAmount > 0 && order.Amount > avgAmount*3 {
		flags = append(flags, FlagHighAmount)
		score += 25
	}

	// Rule 3: shipping address differs from the address on user profile.
	var profileAddress string
	err = d.db.QueryRow(ctx,
		`SELECT COALESCE(default_shipping_address, '') FROM user_profiles WHERE user_id = $1`,
		order.UserID,
	).Scan(&profileAddress)
	if err != nil {
		d.log.Warn("fraud: profile query failed", zap.Error(err))
	} else if profileAddress != "" && profileAddress != order.ShippingAddress {
		flags = append(flags, FlagAddressMismatch)
		score += 20
	}

	// Rule 4: payment from a card added within the last 24 hours + high amount.
	newCard := !order.CardAdded.IsZero() && time.Since(order.CardAdded) < 24*time.Hour
	if newCard && order.Amount > 500 {
		flags = append(flags, FlagNewCardHighAmt)
		score += 25
	}

	if score > 100 {
		score = 100
	}

	result := &FraudResult{
		OrderID:     order.OrderID,
		UserID:      order.UserID,
		Score:       score,
		Flagged:     score >= 70,
		Flags:       flags,
		EvaluatedAt: time.Now().UTC(),
	}

	// Persist the fraud result.
	if err := d.persist(ctx, result); err != nil {
		d.log.Error("fraud: persist result failed", zap.Error(err))
		return result, err
	}

	// Append to order history for future avg calculations.
	if _, err := d.db.Exec(ctx,
		`INSERT INTO fraud_order_history (order_id, user_id, amount, created_at)
		 VALUES ($1, $2, $3, NOW())
		 ON CONFLICT (order_id) DO NOTHING`,
		order.OrderID, order.UserID, order.Amount,
	); err != nil {
		d.log.Warn("fraud: order history insert failed", zap.Error(err))
	}

	d.log.Info("fraud: evaluation complete",
		zap.String("order_id", order.OrderID),
		zap.Int("score", score),
		zap.Bool("flagged", result.Flagged),
	)
	return result, nil
}

func (d *Detector) persist(ctx context.Context, r *FraudResult) error {
	flagsStr := make([]string, len(r.Flags))
	for i, f := range r.Flags {
		flagsStr[i] = string(f)
	}
	_, err := d.db.Exec(ctx, `
		INSERT INTO fraud_results (order_id, user_id, score, flagged, flags, evaluated_at)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (order_id) DO UPDATE
		  SET score = EXCLUDED.score,
		      flagged = EXCLUDED.flagged,
		      flags = EXCLUDED.flags,
		      evaluated_at = EXCLUDED.evaluated_at`,
		r.OrderID, r.UserID, r.Score, r.Flagged, flagsStr, r.EvaluatedAt,
	)
	return err
}

// GetResult fetches a stored fraud result by order ID.
func (d *Detector) GetResult(ctx context.Context, orderID string) (*FraudResult, error) {
	var r FraudResult
	var flags []string
	err := d.db.QueryRow(ctx, `
		SELECT order_id, user_id, score, flagged, flags, evaluated_at
		FROM fraud_results WHERE order_id = $1`, orderID,
	).Scan(&r.OrderID, &r.UserID, &r.Score, &r.Flagged, &flags, &r.EvaluatedAt)
	if err != nil {
		return nil, err
	}
	for _, f := range flags {
		r.Flags = append(r.Flags, RiskFlag(f))
	}
	return &r, nil
}

// ListFlagged returns all fraud results with flagged = true, newest first.
func (d *Detector) ListFlagged(ctx context.Context, limit int) ([]FraudResult, error) {
	rows, err := d.db.Query(ctx, `
		SELECT order_id, user_id, score, flagged, flags, evaluated_at
		FROM fraud_results WHERE flagged = true
		ORDER BY evaluated_at DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var results []FraudResult
	for rows.Next() {
		var r FraudResult
		var flags []string
		if err := rows.Scan(&r.OrderID, &r.UserID, &r.Score, &r.Flagged, &flags, &r.EvaluatedAt); err != nil {
			return nil, err
		}
		for _, f := range flags {
			r.Flags = append(r.Flags, RiskFlag(f))
		}
		results = append(results, r)
	}
	return results, nil
}
