package cqrs

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"
)

// OrderReadRecord is the denormalized, query-optimized representation of an
// order. Stored in the order_read_model materialized table.
type OrderReadRecord struct {
	OrderID     string          `json:"order_id"`
	UserName    string          `json:"user_name"`
	UserEmail   string          `json:"user_email"`
	Items       json.RawMessage `json:"items"`        // pre-serialised JSON array
	TotalAmount float64         `json:"total_amount"`
	Status      string          `json:"status"`
	CancelReason string         `json:"cancel_reason,omitempty"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
}

// ReadModel provides query-side operations on the denormalized read table.
type ReadModel struct {
	db  *pgxpool.Pool
	log *zap.Logger
}

// NewReadModel constructs a ReadModel.
func NewReadModel(db *pgxpool.Pool, log *zap.Logger) *ReadModel {
	return &ReadModel{db: db, log: log}
}

// GetByOrderID fetches a single denormalized order by its ID.
func (rm *ReadModel) GetByOrderID(ctx context.Context, orderID string) (*OrderReadRecord, error) {
	var r OrderReadRecord
	err := rm.db.QueryRow(ctx, `
		SELECT order_id, user_name, user_email, items_json, total_amount,
		       status, COALESCE(cancel_reason, ''), created_at, updated_at
		FROM order_read_model
		WHERE order_id = $1`, orderID,
	).Scan(
		&r.OrderID, &r.UserName, &r.UserEmail, &r.Items,
		&r.TotalAmount, &r.Status, &r.CancelReason, &r.CreatedAt, &r.UpdatedAt,
	)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, fmt.Errorf("read_model: order %q not found", orderID)
		}
		return nil, fmt.Errorf("read_model: get order: %w", err)
	}
	return &r, nil
}

// ListByUser returns all denormalized orders for a given user, newest first.
func (rm *ReadModel) ListByUser(ctx context.Context, userEmail string, limit int) ([]OrderReadRecord, error) {
	rows, err := rm.db.Query(ctx, `
		SELECT order_id, user_name, user_email, items_json, total_amount,
		       status, COALESCE(cancel_reason, ''), created_at, updated_at
		FROM order_read_model
		WHERE user_email = $1
		ORDER BY created_at DESC
		LIMIT $2`, userEmail, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("read_model: list orders: %w", err)
	}
	defer rows.Close()

	var result []OrderReadRecord
	for rows.Next() {
		var r OrderReadRecord
		if err := rows.Scan(
			&r.OrderID, &r.UserName, &r.UserEmail, &r.Items,
			&r.TotalAmount, &r.Status, &r.CancelReason, &r.CreatedAt, &r.UpdatedAt,
		); err != nil {
			return nil, err
		}
		result = append(result, r)
	}
	return result, nil
}

// Upsert inserts or replaces a read model record (called by the projector).
func (rm *ReadModel) Upsert(ctx context.Context, r OrderReadRecord) error {
	_, err := rm.db.Exec(ctx, `
		INSERT INTO order_read_model
			(order_id, user_name, user_email, items_json, total_amount, status, cancel_reason, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (order_id) DO UPDATE SET
			user_name     = EXCLUDED.user_name,
			user_email    = EXCLUDED.user_email,
			items_json    = EXCLUDED.items_json,
			total_amount  = EXCLUDED.total_amount,
			status        = EXCLUDED.status,
			cancel_reason = EXCLUDED.cancel_reason,
			updated_at    = EXCLUDED.updated_at`,
		r.OrderID, r.UserName, r.UserEmail, r.Items,
		r.TotalAmount, r.Status, r.CancelReason, r.CreatedAt, r.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("read_model: upsert: %w", err)
	}
	rm.log.Info("read_model: upserted", zap.String("order_id", r.OrderID), zap.String("status", r.Status))
	return nil
}

// UpdateStatus patches only the status (and optionally cancel_reason) column.
func (rm *ReadModel) UpdateStatus(ctx context.Context, orderID, status, cancelReason string) error {
	_, err := rm.db.Exec(ctx, `
		UPDATE order_read_model
		SET status = $2, cancel_reason = $3, updated_at = NOW()
		WHERE order_id = $1`,
		orderID, status, cancelReason,
	)
	if err != nil {
		return fmt.Errorf("read_model: update status: %w", err)
	}
	rm.log.Info("read_model: status updated",
		zap.String("order_id", orderID),
		zap.String("status", status),
	)
	return nil
}
