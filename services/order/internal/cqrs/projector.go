package cqrs

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"go.uber.org/zap"

	sharedevents "gitlab.com/w11ga/event-driven-ecommerce/shared/events"
)

const (
	projectorQueue    = "order.cqrs.projector"
	projectorExchange = "ecommerce.events"
)

// projectedItem is the JSON shape stored in the items_json column.
type projectedItem struct {
	ProductID   string  `json:"product_id"`
	ProductName string  `json:"product_name"`
	Quantity    int     `json:"quantity"`
	Price       float64 `json:"price"`
}

// Projector consumes order.* events and keeps the read model in sync.
type Projector struct {
	conn *amqp.Connection
	rm   *ReadModel
	log  *zap.Logger
}

// NewProjector constructs a Projector.
func NewProjector(conn *amqp.Connection, rm *ReadModel, log *zap.Logger) *Projector {
	return &Projector{conn: conn, rm: rm, log: log}
}

// Start begins consuming order events and blocks until ctx is cancelled.
func (p *Projector) Start(ctx context.Context) error {
	ch, err := p.conn.Channel()
	if err != nil {
		return fmt.Errorf("projector: open channel: %w", err)
	}
	defer ch.Close()

	if err := ch.ExchangeDeclare(projectorExchange, "topic", true, false, false, false, nil); err != nil {
		return fmt.Errorf("projector: declare exchange: %w", err)
	}

	q, err := ch.QueueDeclare(projectorQueue, true, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("projector: declare queue: %w", err)
	}

	// Bind to all three order lifecycle events.
	for _, key := range []string{
		sharedevents.OrderCreated,
		sharedevents.OrderConfirmed,
		sharedevents.OrderCancelled,
	} {
		if err := ch.QueueBind(q.Name, key, projectorExchange, false, nil); err != nil {
			return fmt.Errorf("projector: bind %s: %w", key, err)
		}
	}

	msgs, err := ch.Consume(q.Name, "", false, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("projector: consume: %w", err)
	}

	p.log.Info("projector: listening for order events")

	for {
		select {
		case <-ctx.Done():
			return nil
		case msg, ok := <-msgs:
			if !ok {
				return fmt.Errorf("projector: channel closed")
			}
			if err := p.handle(ctx, msg); err != nil {
				p.log.Error("projector: handle error", zap.Error(err))
				msg.Nack(false, true) //nolint:errcheck
			} else {
				msg.Ack(false) //nolint:errcheck
			}
		}
	}
}

// handle dispatches an AMQP message to the appropriate projection function.
func (p *Projector) handle(ctx context.Context, msg amqp.Delivery) error {
	var event sharedevents.Event
	if err := json.Unmarshal(msg.Body, &event); err != nil {
		return fmt.Errorf("projector: unmarshal event: %w", err)
	}

	switch event.Type {
	case sharedevents.OrderCreated:
		return p.projectOrderCreated(ctx, event)
	case sharedevents.OrderConfirmed:
		return p.projectOrderConfirmed(ctx, event)
	case sharedevents.OrderCancelled:
		return p.projectOrderCancelled(ctx, event)
	default:
		p.log.Warn("projector: unknown event type", zap.String("type", event.Type))
		return nil
	}
}

// projectOrderCreated handles order.created → INSERT into read model.
func (p *Projector) projectOrderCreated(ctx context.Context, event sharedevents.Event) error {
	b, _ := json.Marshal(event.Payload)
	var payload sharedevents.OrderCreatedPayload
	if err := json.Unmarshal(b, &payload); err != nil {
		return fmt.Errorf("projector: unmarshal OrderCreated payload: %w", err)
	}

	// Build the items JSON for the read model.
	items := make([]projectedItem, len(payload.Items))
	for i, it := range payload.Items {
		items[i] = projectedItem{
			ProductID:   it.ProductID,
			ProductName: "", // enriched asynchronously when product catalog is queryable
			Quantity:    it.Quantity,
			Price:       it.Price,
		}
	}
	itemsJSON, _ := json.Marshal(items)

	now := time.Now().UTC()
	record := OrderReadRecord{
		OrderID:     payload.OrderID,
		UserName:    "", // enriched on first successful lookup or left blank
		UserEmail:   "",
		Items:       json.RawMessage(itemsJSON),
		TotalAmount: payload.TotalAmount,
		Status:      "PENDING",
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	return p.rm.Upsert(ctx, record)
}

// projectOrderConfirmed handles order.confirmed → update status = CONFIRMED.
func (p *Projector) projectOrderConfirmed(ctx context.Context, event sharedevents.Event) error {
	b, _ := json.Marshal(event.Payload)
	var payload sharedevents.OrderConfirmedPayload
	if err := json.Unmarshal(b, &payload); err != nil {
		return fmt.Errorf("projector: unmarshal OrderConfirmed payload: %w", err)
	}
	return p.rm.UpdateStatus(ctx, payload.OrderID, "CONFIRMED", "")
}

// projectOrderCancelled handles order.cancelled → update status + reason.
func (p *Projector) projectOrderCancelled(ctx context.Context, event sharedevents.Event) error {
	b, _ := json.Marshal(event.Payload)
	var payload sharedevents.OrderCancelledPayload
	if err := json.Unmarshal(b, &payload); err != nil {
		return fmt.Errorf("projector: unmarshal OrderCancelled payload: %w", err)
	}
	return p.rm.UpdateStatus(ctx, payload.OrderID, "CANCELLED", payload.Reason)
}
