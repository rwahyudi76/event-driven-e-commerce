package repository

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"gitlab.com/w11ga/event-driven-ecommerce/product/internal/models"
)

// BatchReserveResult holds the outcome for a single item in a batch reservation.
type BatchReserveResult struct {
	ProductID string
	Quantity  int
	Success   bool
	Err       error
}

// BatchUpdateStock processes a slice of StockReservations inside a single
// database transaction. It reserves stock for each item atomically using
// optimistic locking (WHERE stock >= quantity). On any failure the entire
// transaction is rolled back and the failed reservation is identified in the
// returned results slice so the caller can publish stock_insufficient.
func (r *ProductRepo) BatchUpdateStock(ctx context.Context, reservations []models.StockReservation) ([]BatchReserveResult, error) {
	results := make([]BatchReserveResult, len(reservations))

	tx, err := r.db.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, fmt.Errorf("BatchUpdateStock: begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	const reserveQ = `
		UPDATE products
		SET stock    = stock    - $2,
		    reserved = reserved + $2
		WHERE id = $1 AND is_active = TRUE AND stock >= $2`

	const logQ = `
		INSERT INTO inventory_logs (product_id, change, reason, order_id)
		VALUES ($1, $2, $3, $4)`

	for i, res := range reservations {
		results[i] = BatchReserveResult{
			ProductID: res.ProductID,
			Quantity:  res.Quantity,
		}

		tag, err := tx.Exec(ctx, reserveQ, res.ProductID, res.Quantity)
		if err != nil {
			_ = tx.Rollback(ctx)
			results[i].Err = fmt.Errorf("BatchUpdateStock: exec reserve for %s: %w", res.ProductID, err)
			return results, results[i].Err
		}

		if tag.RowsAffected() == 0 {
			// Stock condition failed — not enough available.
			_ = tx.Rollback(ctx)
			results[i].Err = ErrInsufficientStock
			results[i].Success = false
			return results, nil // caller inspects results; not a hard error
		}

		// Write inventory log inside the same transaction.
		if _, err := tx.Exec(ctx, logQ,
			res.ProductID, -res.Quantity, models.ReasonReserve, res.OrderID,
		); err != nil {
			_ = tx.Rollback(ctx)
			return nil, fmt.Errorf("BatchUpdateStock: log inventory for %s: %w", res.ProductID, err)
		}

		results[i].Success = true
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("BatchUpdateStock: commit: %w", err)
	}

	return results, nil
}

// BatchReleaseStock returns stock for all items in an order in a single
// transaction. Used by the order.cancelled consumer to undo reservations.
func (r *ProductRepo) BatchReleaseStock(ctx context.Context, reservations []models.StockReservation) error {
	tx, err := r.db.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return fmt.Errorf("BatchReleaseStock: begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	const releaseQ = `
		UPDATE products
		SET stock    = stock    + $2,
		    reserved = reserved - $2
		WHERE id = $1 AND is_active = TRUE`

	const logQ = `
		INSERT INTO inventory_logs (product_id, change, reason, order_id)
		VALUES ($1, $2, $3, $4)`

	for _, res := range reservations {
		if _, err := tx.Exec(ctx, releaseQ, res.ProductID, res.Quantity); err != nil {
			return fmt.Errorf("BatchReleaseStock: release %s: %w", res.ProductID, err)
		}

		if _, err := tx.Exec(ctx, logQ,
			res.ProductID, res.Quantity, models.ReasonRelease, res.OrderID,
		); err != nil {
			return fmt.Errorf("BatchReleaseStock: log %s: %w", res.ProductID, err)
		}
	}

	return tx.Commit(ctx)
}
