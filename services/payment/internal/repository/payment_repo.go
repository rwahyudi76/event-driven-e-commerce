package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"gitlab.com/w11ga/event-driven-ecommerce/payment/internal/models"
)

// PaymentRepo handles all persistence for Payment records.
type PaymentRepo struct {
	db *pgxpool.Pool
}

// NewPaymentRepo constructs a PaymentRepo backed by the given connection pool.
func NewPaymentRepo(db *pgxpool.Pool) *PaymentRepo {
	return &PaymentRepo{db: db}
}

// Create inserts a new payment row and returns the populated Payment.
func (r *PaymentRepo) Create(ctx context.Context, p *models.Payment) (*models.Payment, error) {
	const q = `
		INSERT INTO payments
			(id, order_id, amount, status, transaction_id, payment_method, failure_reason, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING id, order_id, amount, status, transaction_id, payment_method, failure_reason, created_at, updated_at`

	now := time.Now().UTC()
	p.CreatedAt = now
	p.UpdatedAt = now

	row := r.db.QueryRow(ctx, q,
		p.ID, p.OrderID, p.Amount, string(p.Status),
		p.TransactionID, string(p.PaymentMethod), p.FailureReason,
		now, now,
	)
	return scanPayment(row)
}

// FindByOrderID retrieves the payment for a given order. Returns
// ErrPaymentNotFound when no row exists.
func (r *PaymentRepo) FindByOrderID(ctx context.Context, orderID string) (*models.Payment, error) {
	const q = `
		SELECT id, order_id, amount, status, transaction_id, payment_method, failure_reason, created_at, updated_at
		FROM payments WHERE order_id = $1
		ORDER BY created_at DESC LIMIT 1`

	row := r.db.QueryRow(ctx, q, orderID)
	p, err := scanPayment(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, models.ErrPaymentNotFound
		}
		return nil, fmt.Errorf("payment_repo.FindByOrderID: %w", err)
	}
	return p, nil
}

// UpdateStatus updates the payment status, transaction ID, and failure reason
// for the given payment ID. Returns the updated Payment.
func (r *PaymentRepo) UpdateStatus(
	ctx context.Context,
	id string,
	status models.PaymentStatus,
	transactionID, failureReason string,
) (*models.Payment, error) {
	const q = `
		UPDATE payments
		SET status = $1, transaction_id = $2, failure_reason = $3, updated_at = $4
		WHERE id = $5
		RETURNING id, order_id, amount, status, transaction_id, payment_method, failure_reason, created_at, updated_at`

	row := r.db.QueryRow(ctx, q,
		string(status), transactionID, failureReason, time.Now().UTC(), id,
	)
	p, err := scanPayment(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, models.ErrPaymentNotFound
		}
		return nil, fmt.Errorf("payment_repo.UpdateStatus: %w", err)
	}
	return p, nil
}

// ExistsForOrder returns true when at least one payment row exists for the
// given orderID (used by the idempotency layer).
func (r *PaymentRepo) ExistsForOrder(ctx context.Context, orderID string) (bool, error) {
	const q = `SELECT 1 FROM payments WHERE order_id = $1 LIMIT 1`
	row := r.db.QueryRow(ctx, q, orderID)
	var dummy int
	err := row.Scan(&dummy)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("payment_repo.ExistsForOrder: %w", err)
	}
	return true, nil
}

func scanPayment(s pgx.Row) (*models.Payment, error) {
	var p models.Payment
	var status, method string

	err := s.Scan(
		&p.ID, &p.OrderID, &p.Amount, &status,
		&p.TransactionID, &method, &p.FailureReason,
		&p.CreatedAt, &p.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	p.Status = models.PaymentStatus(status)
	p.PaymentMethod = models.PaymentMethod(method)
	return &p, nil
}
