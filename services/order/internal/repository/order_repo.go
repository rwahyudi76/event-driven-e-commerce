package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"gitlab.com/w11ga/event-driven-ecommerce/order/internal/models"
)

// OrderRepo handles all persistence for the Order aggregate.
type OrderRepo struct {
	db *pgxpool.Pool
}

// NewOrderRepo constructs an OrderRepo backed by the given connection pool.
func NewOrderRepo(db *pgxpool.Pool) *OrderRepo {
	return &OrderRepo{db: db}
}

// Create inserts a new order row and returns the populated Order. Items are
// serialised to JSONB.
func (r *OrderRepo) Create(ctx context.Context, o *models.Order) (*models.Order, error) {
	itemsJSON, err := json.Marshal(o.Items)
	if err != nil {
		return nil, fmt.Errorf("order_repo.Create: marshal items: %w", err)
	}

	const q = `
		INSERT INTO orders (id, user_id, status, total_amount, items, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id, user_id, status, total_amount, items, created_at, updated_at`

	now := time.Now().UTC()
	o.CreatedAt = now
	o.UpdatedAt = now

	row := r.db.QueryRow(ctx, q,
		o.ID, o.UserID, string(o.Status), o.TotalAmount, itemsJSON, now, now,
	)
	return scanOrder(row)
}

// FindByID retrieves a single order by its primary key.
func (r *OrderRepo) FindByID(ctx context.Context, id string) (*models.Order, error) {
	const q = `
		SELECT id, user_id, status, total_amount, items, created_at, updated_at
		FROM orders WHERE id = $1`

	row := r.db.QueryRow(ctx, q, id)
	o, err := scanOrder(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, models.ErrOrderNotFound
		}
		return nil, fmt.Errorf("order_repo.FindByID: %w", err)
	}
	return o, nil
}

// UpdateStatus advances the order to a new status, validating the transition
// via the state machine before writing to the database.
func (r *OrderRepo) UpdateStatus(ctx context.Context, id string, to models.OrderStatus) (*models.Order, error) {
	o, err := r.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}

	sm := models.NewOrderStateMachine()
	if err := sm.Transition(o.Status, to); err != nil {
		return nil, err
	}

	const q = `
		UPDATE orders SET status = $1, updated_at = $2
		WHERE id = $3
		RETURNING id, user_id, status, total_amount, items, created_at, updated_at`

	row := r.db.QueryRow(ctx, q, string(to), time.Now().UTC(), id)
	updated, err := scanOrder(row)
	if err != nil {
		return nil, fmt.Errorf("order_repo.UpdateStatus: %w", err)
	}
	return updated, nil
}

// ListByUserID returns all orders for a user, ordered newest-first.
func (r *OrderRepo) ListByUserID(ctx context.Context, userID string) ([]*models.Order, error) {
	const q = `
		SELECT id, user_id, status, total_amount, items, created_at, updated_at
		FROM orders WHERE user_id = $1 ORDER BY created_at DESC`

	rows, err := r.db.Query(ctx, q, userID)
	if err != nil {
		return nil, fmt.Errorf("order_repo.ListByUserID: %w", err)
	}
	defer rows.Close()

	var orders []*models.Order
	for rows.Next() {
		o, err := scanOrder(rows)
		if err != nil {
			return nil, fmt.Errorf("order_repo.ListByUserID scan: %w", err)
		}
		orders = append(orders, o)
	}
	return orders, rows.Err()
}

// scanOrder reads a single order row from any pgx RowScanner (QueryRow or Rows).
func scanOrder(s pgx.Row) (*models.Order, error) {
	var o models.Order
	var status string
	var itemsJSON []byte

	err := s.Scan(
		&o.ID, &o.UserID, &status, &o.TotalAmount,
		&itemsJSON, &o.CreatedAt, &o.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}

	o.Status = models.OrderStatus(status)
	if err := json.Unmarshal(itemsJSON, &o.Items); err != nil {
		return nil, fmt.Errorf("scanOrder: unmarshal items: %w", err)
	}
	return &o, nil
}
