package consumers

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"go.uber.org/zap"

	"gitlab.com/w11ga/event-driven-ecommerce/shared/broker"
	"gitlab.com/w11ga/event-driven-ecommerce/shared/events"
	productcache "gitlab.com/w11ga/event-driven-ecommerce/product/internal/cache"
	"gitlab.com/w11ga/event-driven-ecommerce/product/internal/models"
	"gitlab.com/w11ga/event-driven-ecommerce/product/internal/repository"
)

// StockConsumer handles order-driven stock mutations.
// It consumes order.created (reserve) and order.cancelled (release) events.
type StockConsumer struct {
	repo   *repository.ProductRepo
	cache  *productcache.ProductCache
	mq     *broker.Client
	logger *zap.Logger
}

// NewStockConsumer returns a ready StockConsumer.
func NewStockConsumer(
	repo *repository.ProductRepo,
	cache *productcache.ProductCache,
	mq *broker.Client,
	logger *zap.Logger,
) *StockConsumer {
	return &StockConsumer{repo: repo, cache: cache, mq: mq, logger: logger}
}

// RegisterConsumers wires both queue bindings to the broker.
// Call this after broker.New() and before the HTTP server starts.
func (c *StockConsumer) RegisterConsumers() error {
	if err := c.mq.Consume(
		"product.order.created",
		events.OrderCreated,
		c.handleOrderCreated,
	); err != nil {
		return fmt.Errorf("StockConsumer: register order.created consumer: %w", err)
	}

	if err := c.mq.Consume(
		"product.order.cancelled",
		events.OrderCancelled,
		c.handleOrderCancelled,
	); err != nil {
		return fmt.Errorf("StockConsumer: register order.cancelled consumer: %w", err)
	}

	c.logger.Info("stock consumers registered")
	return nil
}

// handleOrderCreated is called when an order.created event is delivered.
// It attempts to reserve stock for every line item in the order atomically.
// On success it publishes product.stock_reserved; on failure it publishes
// product.stock_insufficient for the first item that cannot be satisfied.
func (c *StockConsumer) handleOrderCreated(e events.Event) error {
	var payload events.OrderCreatedPayload
	if err := recast(e.Payload, &payload); err != nil {
		c.logger.Error("stock consumer: unmarshal order.created payload", zap.Error(err))
		return err
	}

	c.logger.Info("stock consumer: reserving stock",
		zap.String("order_id", payload.OrderID),
		zap.Int("items", len(payload.Items)),
	)

	// Build reservations slice for the batch update.
	reservations := make([]models.StockReservation, 0, len(payload.Items))
	for _, item := range payload.Items {
		reservations = append(reservations, models.StockReservation{
			ProductID: item.ProductID,
			Quantity:  item.Quantity,
			OrderID:   payload.OrderID,
		})
	}

	results, err := c.repo.BatchUpdateStock(context.Background(), reservations)
	if err != nil {
		c.logger.Error("stock consumer: batch reserve error",
			zap.String("order_id", payload.OrderID),
			zap.Error(err),
		)
		return err
	}

	// Check results — any failure means we cannot confirm the order.
	for _, res := range results {
		if !res.Success {
			// Find the available stock for the error payload.
			available := 0
			if p, fetchErr := c.repo.FindByID(context.Background(), res.ProductID); fetchErr == nil {
				available = p.Stock
			}

			insufficientPayload := events.StockInsufficientPayload{
				OrderID:   payload.OrderID,
				ProductID: res.ProductID,
				Requested: res.Quantity,
				Available: available,
			}
			evt := events.NewEvent(events.StockInsufficient, e.CorrelationID, insufficientPayload)
			if pubErr := c.mq.Publish(context.Background(), evt, events.StockInsufficient); pubErr != nil {
				c.logger.Error("stock consumer: publish stock_insufficient failed",
					zap.String("order_id", payload.OrderID),
					zap.Error(pubErr),
				)
			}

			c.logger.Warn("stock consumer: stock insufficient",
				zap.String("order_id", payload.OrderID),
				zap.String("product_id", res.ProductID),
				zap.Int("requested", res.Quantity),
				zap.Int("available", available),
			)
			return nil // nack not needed; we handled it by publishing insufficient event
		}
	}

	// All items reserved — invalidate product caches and publish reserved event.
	for _, res := range reservations {
		c.cache.Delete(context.Background(), productcache.ProductKey(res.ProductID))
	}
	c.cache.DeletePattern(context.Background(), productcache.ListPattern())

	reservedEvt := events.NewEvent(events.StockReserved, e.CorrelationID, events.StockReservedPayload{
		OrderID:    payload.OrderID,
		ReservedAt: time.Now().UTC(),
	})
	if err := c.mq.Publish(context.Background(), reservedEvt, events.StockReserved); err != nil {
		c.logger.Error("stock consumer: publish stock_reserved failed",
			zap.String("order_id", payload.OrderID),
			zap.Error(err),
		)
		// Non-fatal: return nil so the message is acked; the order saga will
		// time out and the coordinator will handle the missing event.
	}

	c.logger.Info("stock consumer: stock reserved",
		zap.String("order_id", payload.OrderID),
	)
	return nil
}

// handleOrderCancelled is called when an order.cancelled event is delivered.
// It releases all reserved stock back to the available pool and publishes
// product.stock_released.
func (c *StockConsumer) handleOrderCancelled(e events.Event) error {
	var payload events.OrderCancelledPayload
	if err := recast(e.Payload, &payload); err != nil {
		c.logger.Error("stock consumer: unmarshal order.cancelled payload", zap.Error(err))
		return err
	}

	c.logger.Info("stock consumer: releasing stock",
		zap.String("order_id", payload.OrderID),
		zap.String("reason", payload.Reason),
	)

	// We need the items to know what to release. The order.cancelled payload
	// does not carry line items — query inventory_logs for this order instead.
	reservations, err := c.getReservationsForOrder(context.Background(), payload.OrderID)
	if err != nil {
		c.logger.Error("stock consumer: query reservations failed",
			zap.String("order_id", payload.OrderID),
			zap.Error(err),
		)
		return err
	}

	if len(reservations) == 0 {
		c.logger.Warn("stock consumer: no reservations found for order, skipping release",
			zap.String("order_id", payload.OrderID),
		)
		return nil
	}

	if err := c.repo.BatchReleaseStock(context.Background(), reservations); err != nil {
		c.logger.Error("stock consumer: batch release failed",
			zap.String("order_id", payload.OrderID),
			zap.Error(err),
		)
		return err
	}

	// Invalidate caches for all affected products.
	for _, res := range reservations {
		c.cache.Delete(context.Background(), productcache.ProductKey(res.ProductID))
	}
	c.cache.DeletePattern(context.Background(), productcache.ListPattern())

	releasedEvt := events.NewEvent(events.StockReleased, e.CorrelationID, events.StockReleasedPayload{
		OrderID:    payload.OrderID,
		ReleasedAt: time.Now().UTC(),
	})
	if err := c.mq.Publish(context.Background(), releasedEvt, events.StockReleased); err != nil {
		c.logger.Error("stock consumer: publish stock_released failed",
			zap.String("order_id", payload.OrderID),
			zap.Error(err),
		)
	}

	c.logger.Info("stock consumer: stock released", zap.String("order_id", payload.OrderID))
	return nil
}

// getReservationsForOrder queries inventory_logs to rebuild the reservation
// list for a given order (reason = 'reserve').
func (c *StockConsumer) getReservationsForOrder(ctx context.Context, orderID string) ([]models.StockReservation, error) {
	const q = `
		SELECT product_id, ABS(change) AS quantity
		FROM inventory_logs
		WHERE order_id = $1 AND reason = 'reserve'`

	rows, err := c.repo.DB().Query(ctx, q, orderID)
	if err != nil {
		return nil, fmt.Errorf("getReservationsForOrder: %w", err)
	}
	defer rows.Close()

	var out []models.StockReservation
	for rows.Next() {
		var res models.StockReservation
		res.OrderID = orderID
		if err := rows.Scan(&res.ProductID, &res.Quantity); err != nil {
			return nil, fmt.Errorf("getReservationsForOrder scan: %w", err)
		}
		out = append(out, res)
	}
	return out, rows.Err()
}

// recast round-trips an any payload through JSON to unmarshal into dst.
func recast(src any, dst any) error {
	b, err := json.Marshal(src)
	if err != nil {
		return fmt.Errorf("recast marshal: %w", err)
	}
	return json.Unmarshal(b, dst)
}
