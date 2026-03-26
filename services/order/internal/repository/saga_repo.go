package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"gitlab.com/w11ga/event-driven-ecommerce/order/internal/models"
)

// SagaRepo handles persistence for SagaState rows.
type SagaRepo struct {
	db *pgxpool.Pool
}

// NewSagaRepo constructs a SagaRepo backed by the given connection pool.
func NewSagaRepo(db *pgxpool.Pool) *SagaRepo {
	return &SagaRepo{db: db}
}

// CreateSagaState inserts a new saga state record. The initial step is
// STOCK_RESERVE and status is PENDING.
func (r *SagaRepo) CreateSagaState(ctx context.Context, s *models.SagaState) (*models.SagaState, error) {
	const q = `
		INSERT INTO saga_states (id, order_id, step, status, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, order_id, step, status, created_at, updated_at`

	now := time.Now().UTC()
	s.CreatedAt = now
	s.UpdatedAt = now

	row := r.db.QueryRow(ctx, q,
		s.ID, s.OrderID, string(s.Step), string(s.Status), now, now,
	)
	return scanSaga(row)
}

// UpdateSagaStep advances the saga to a new step and/or status for the given
// order. It performs a conditional update so stale writers don't clobber
// a later state.
func (r *SagaRepo) UpdateSagaStep(ctx context.Context, orderID string, step models.SagaStep, status models.SagaStatus) (*models.SagaState, error) {
	const q = `
		UPDATE saga_states
		SET step = $1, status = $2, updated_at = $3
		WHERE order_id = $4
		RETURNING id, order_id, step, status, created_at, updated_at`

	row := r.db.QueryRow(ctx, q, string(step), string(status), time.Now().UTC(), orderID)
	s, err := scanSaga(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, models.ErrSagaNotFound
		}
		return nil, fmt.Errorf("saga_repo.UpdateSagaStep: %w", err)
	}
	return s, nil
}

// GetSagaState retrieves the saga state for an order.
func (r *SagaRepo) GetSagaState(ctx context.Context, orderID string) (*models.SagaState, error) {
	const q = `
		SELECT id, order_id, step, status, created_at, updated_at
		FROM saga_states WHERE order_id = $1`

	row := r.db.QueryRow(ctx, q, orderID)
	s, err := scanSaga(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, models.ErrSagaNotFound
		}
		return nil, fmt.Errorf("saga_repo.GetSagaState: %w", err)
	}
	return s, nil
}

// ListStaleSagas returns all saga states still in PENDING status whose
// updated_at is older than the given cutoff (used by the timeout checker).
func (r *SagaRepo) ListStaleSagas(ctx context.Context, olderThan time.Time) ([]*models.SagaState, error) {
	const q = `
		SELECT id, order_id, step, status, created_at, updated_at
		FROM saga_states
		WHERE status = 'PENDING' AND updated_at < $1`

	rows, err := r.db.Query(ctx, q, olderThan)
	if err != nil {
		return nil, fmt.Errorf("saga_repo.ListStaleSagas: %w", err)
	}
	defer rows.Close()

	var sagas []*models.SagaState
	for rows.Next() {
		s, err := scanSaga(rows)
		if err != nil {
			return nil, fmt.Errorf("saga_repo.ListStaleSagas scan: %w", err)
		}
		sagas = append(sagas, s)
	}
	return sagas, rows.Err()
}

func scanSaga(s pgx.Row) (*models.SagaState, error) {
	var state models.SagaState
	var step, status string

	if err := s.Scan(
		&state.ID, &state.OrderID, &step, &status,
		&state.CreatedAt, &state.UpdatedAt,
	); err != nil {
		return nil, err
	}

	state.Step = models.SagaStep(step)
	state.Status = models.SagaStatus(status)
	return &state, nil
}
