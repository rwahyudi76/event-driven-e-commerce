package cqrs

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	amqp "github.com/rabbitmq/amqp091-go"
	"go.uber.org/zap"

	sharedevents "gitlab.com/w11ga/event-driven-ecommerce/shared/events"
)

// CreateOrderCommand carries everything needed to create a new order.
type CreateOrderCommand struct {
	UserID string
	Items  []OrderItemCmd
}

// OrderItemCmd is a single line item inside a CreateOrderCommand.
type OrderItemCmd struct {
	ProductID string
	Quantity  int
	Price     float64
}

// Validate returns an error if the command fails basic sanity checks.
func (c *CreateOrderCommand) Validate() error {
	if c.UserID == "" {
		return fmt.Errorf("write_model: user_id is required")
	}
	if len(c.Items) == 0 {
		return fmt.Errorf("write_model: at least one item is required")
	}
	for i, it := range c.Items {
		if it.ProductID == "" {
			return fmt.Errorf("write_model: item[%d]: product_id is required", i)
		}
		if it.Quantity <= 0 {
			return fmt.Errorf("write_model: item[%d]: quantity must be > 0", i)
		}
		if it.Price < 0 {
			return fmt.Errorf("write_model: item[%d]: price must be >= 0", i)
		}
	}
	return nil
}

// OrderWriteRecord is what gets stored in the normalized write-side orders table.
type OrderWriteRecord struct {
	ID          string    `json:"id"`
	UserID      string    `json:"user_id"`
	Status      string    `json:"status"`
	TotalAmount float64   `json:"total_amount"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

const exchangeName = "ecommerce.events"

// WriteModel handles command-side operations: validate → persist → publish.
type WriteModel struct {
	db   *pgxpool.Pool
	amqp *amqp.Channel
	log  *zap.Logger
}

// NewWriteModel constructs a WriteModel.
func NewWriteModel(db *pgxpool.Pool, ch *amqp.Channel, log *zap.Logger) *WriteModel {
	return &WriteModel{db: db, amqp: ch, log: log}
}

// HandleCreateOrder processes a CreateOrderCommand:
// 1. Validates the command.
// 2. Persists the order + items in a transaction.
// 3. Publishes order.created to the event bus.
func (w *WriteModel) HandleCreateOrder(ctx context.Context, cmd CreateOrderCommand) (*OrderWriteRecord, error) {
	if err := cmd.Validate(); err != nil {
		return nil, err
	}

	orderID := uuid.NewString()
	now := time.Now().UTC()

	var total float64
	for _, it := range cmd.Items {
		total += it.Price * float64(it.Quantity)
	}

	// ---- Transactional write -----------------------------------------------
	tx, err := w.db.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("write_model: begin tx: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	if _, err := tx.Exec(ctx, `
		INSERT INTO orders (id, user_id, status, total_amount, created_at, updated_at)
		VALUES ($1, $2, 'PENDING', $3, $4, $4)`,
		orderID, cmd.UserID, total, now,
	); err != nil {
		return nil, fmt.Errorf("write_model: insert order: %w", err)
	}

	for _, it := range cmd.Items {
		if _, err := tx.Exec(ctx, `
			INSERT INTO order_items (id, order_id, product_id, quantity, price)
			VALUES ($1, $2, $3, $4, $5)`,
			uuid.NewString(), orderID, it.ProductID, it.Quantity, it.Price,
		); err != nil {
			return nil, fmt.Errorf("write_model: insert item: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("write_model: commit tx: %w", err)
	}

	// ---- Publish event -----------------------------------------------------
	items := make([]sharedevents.OrderItem, len(cmd.Items))
	for i, it := range cmd.Items {
		items[i] = sharedevents.OrderItem{
			ProductID: it.ProductID,
			Quantity:  it.Quantity,
			Price:     it.Price,
		}
	}

	event := sharedevents.NewEvent(sharedevents.OrderCreated, orderID,
		sharedevents.OrderCreatedPayload{
			OrderID:     orderID,
			UserID:      cmd.UserID,
			Items:       items,
			TotalAmount: total,
		},
	)

	body, _ := json.Marshal(event)
	if err := w.amqp.PublishWithContext(ctx, exchangeName, sharedevents.OrderCreated, false, false,
		amqp.Publishing{
			ContentType:  "application/json",
			DeliveryMode: amqp.Persistent,
			Body:         body,
		},
	); err != nil {
		// Log but don't fail — the order is persisted; a retry/outbox can resend.
		w.log.Error("write_model: publish order.created failed", zap.Error(err))
	}

	w.log.Info("write_model: order created",
		zap.String("order_id", orderID),
		zap.Float64("total", total),
	)

	return &OrderWriteRecord{
		ID:          orderID,
		UserID:      cmd.UserID,
		Status:      "PENDING",
		TotalAmount: total,
		CreatedAt:   now,
		UpdatedAt:   now,
	}, nil
}
