# Event Flows

All inter-service communication uses a RabbitMQ topic exchange named `ecommerce.events`. The routing key for each event matches its event type string (e.g. `order.created`).

---

## Event Catalog

### order.created

| Field | Value |
|---|---|
| Publisher | Order Service |
| Consumers | Product Service |
| Routing key | `order.created` |
| Trigger | A new order is persisted and the saga is initialised |

**Payload schema**:

```json
{
  "id": "018e...",
  "type": "order.created",
  "correlation_id": "<order_id>",
  "timestamp": "2026-03-01T10:00:00Z",
  "version": 1,
  "payload": {
    "order_id": "018e...",
    "user_id": "018e...",
    "items": [
      {"product_id": "018e...", "quantity": 2, "price": 149.99}
    ],
    "total_amount": 299.98
  }
}
```

---

### product.stock_reserved

| Field | Value |
|---|---|
| Publisher | Product Service |
| Consumers | Order Service, Payment Service |
| Routing key | `product.stock_reserved` |
| Trigger | Stock successfully reserved for an order |

**Payload schema**:

```json
{
  "payload": {
    "order_id": "018e...",
    "reserved_at": "2026-03-01T10:00:01Z"
  }
}
```

**Side effects on consumers**:
- Order Service: advances saga step to `PAYMENT_PROCESS`.
- Payment Service: auto-initiates payment processing.

---

### product.stock_insufficient

| Field | Value |
|---|---|
| Publisher | Product Service |
| Consumers | Order Service |
| Routing key | `product.stock_insufficient` |
| Trigger | Requested quantity exceeds available stock |

**Payload schema**:

```json
{
  "payload": {
    "order_id": "018e...",
    "product_id": "018e...",
    "requested": 5,
    "available": 2
  }
}
```

**Side effects**: Order Service cancels the order immediately (no stock was reserved so no compensation needed).

---

### product.stock_released

| Field | Value |
|---|---|
| Publisher | Product Service |
| Consumers | (informational — no mandatory consumer) |
| Routing key | `product.stock_released` |
| Trigger | Previously reserved stock returned to the available pool |

**Payload schema**:

```json
{
  "payload": {
    "order_id": "018e...",
    "released_at": "2026-03-01T10:00:05Z"
  }
}
```

---

### payment.completed

| Field | Value |
|---|---|
| Publisher | Payment Service |
| Consumers | Order Service |
| Routing key | `payment.completed` |
| Trigger | Payment gateway simulation returns success |

**Payload schema**:

```json
{
  "payload": {
    "order_id": "018e...",
    "payment_id": "018e...",
    "amount": 299.98,
    "transaction_id": "txn_abc123xyz"
  }
}
```

**Side effects**: Order Service confirms the order (`CONFIRMED`), advances saga to `ORDER_CONFIRM/COMPLETED`, publishes `order.confirmed`.

---

### payment.failed

| Field | Value |
|---|---|
| Publisher | Payment Service |
| Consumers | Order Service |
| Routing key | `payment.failed` |
| Trigger | Payment gateway simulation returns failure |

**Payload schema**:

```json
{
  "payload": {
    "order_id": "018e...",
    "payment_id": "018e...",
    "reason": "simulated gateway decline"
  }
}
```

**Side effects**: Order Service cancels the order, marks saga `FAILED`, publishes `order.cancelled` (which triggers stock release + notification).

---

### order.confirmed

| Field | Value |
|---|---|
| Publisher | Order Service |
| Consumers | Notification Service |
| Routing key | `order.confirmed` |
| Trigger | Payment completed — order is fully confirmed |

**Payload schema**:

```json
{
  "payload": {
    "order_id": "018e...",
    "user_id": "018e...",
    "confirmed_at": "2026-03-01T10:00:06Z"
  }
}
```

---

### order.cancelled

| Field | Value |
|---|---|
| Publisher | Order Service |
| Consumers | Product Service, Notification Service |
| Routing key | `order.cancelled` |
| Trigger | Payment failure, insufficient stock, or saga timeout |

**Payload schema**:

```json
{
  "payload": {
    "order_id": "018e...",
    "reason": "payment failed: simulated gateway decline",
    "cancelled_at": "2026-03-01T10:00:07Z"
  }
}
```

**Side effects**:
- Product Service: releases reserved stock, publishes `product.stock_released`.
- Notification Service: sends cancellation notification.

---

### notification.sent

| Field | Value |
|---|---|
| Publisher | Notification Service |
| Consumers | (audit log only) |
| Routing key | `notification.sent` |
| Trigger | Email or push notification successfully dispatched |

**Payload schema**:

```json
{
  "payload": {
    "order_id": "018e...",
    "user_id": "018e...",
    "channel": "email",
    "message_id": "msg_xyz"
  }
}
```

---

## Sequence Diagrams

### Saga Happy Path

```
Order Svc          Product Svc        Payment Svc       Notification Svc
    │                   │                  │                  │
    │──order.created────►│                  │                  │
    │                   │ reserve stock     │                  │
    │◄──stock_reserved───│                  │                  │
    │ (saga:PAYMENT)     │                  │                  │
    │                   │──stock_reserved───────────────────────►│
    │                   │                 ►│  process payment │
    │◄───────────────────────payment.completed                │
    │ UPDATE CONFIRMED   │                  │                  │
    │──order.confirmed──────────────────────────────────────►│
    │                   │                  │              send email
```

### Saga Failure Path (payment fails)

```
Order Svc          Product Svc        Payment Svc       Notification Svc
    │                   │                  │                  │
    │──order.created────►│                  │                  │
    │◄──stock_reserved───│──stock_reserved────────────────────►│
    │                   │                 ►│  payment FAILS   │
    │◄───────────────────────payment.failed                   │
    │ UPDATE CANCELLED   │                  │                  │
    │──order.cancelled──►│                  │                  │
    │                   │ release stock     │                  │
    │                   │──stock_released                     │
    │──order.cancelled──────────────────────────────────────►│
    │                   │                  │              send cancellation
```

### Saga Failure Path (insufficient stock)

```
Order Svc          Product Svc        Payment Svc
    │                   │                  │
    │──order.created────►│                  │
    │                   │ no stock          │
    │◄──stock_insufficient                  │
    │ UPDATE CANCELLED   │                  │
    │ (no payment step)  │                  │
```

### Saga Timeout

```
Order Svc (timeout checker — runs every 1 minute)
    │
    │  scan saga_states WHERE status=PENDING AND updated_at < (now - 5min)
    │  for each stale saga:
    │    UPDATE order → TIMED_OUT
    │    UPDATE saga  → FAILED
    │    PUBLISH order.cancelled {reason: "saga timed out after 5 minutes"}
```

---

## RabbitMQ Queue Configuration

| Queue | Binding key | DLQ | Max retries | Consumer |
|---|---|---|---|---|
| `order.created.q` | `order.created` | `order.created.dlq` | 3 | Product Service |
| `stock.reserved.order.q` | `product.stock_reserved` | `stock.reserved.order.dlq` | 3 | Order Service |
| `stock.reserved.payment.q` | `product.stock_reserved` | `stock.reserved.payment.dlq` | 3 | Payment Service |
| `stock.insufficient.q` | `product.stock_insufficient` | `stock.insufficient.dlq` | 3 | Order Service |
| `order.cancelled.product.q` | `order.cancelled` | `order.cancelled.product.dlq` | 3 | Product Service |
| `payment.completed.q` | `payment.completed` | `payment.completed.dlq` | 3 | Order Service |
| `payment.failed.q` | `payment.failed` | `payment.failed.dlq` | 3 | Order Service |
| `order.confirmed.notification.q` | `order.confirmed` | `order.confirmed.notification.dlq` | 3 | Notification Service |
| `order.cancelled.notification.q` | `order.cancelled` | `order.cancelled.notification.dlq` | 3 | Notification Service |

All queues and the exchange are declared as **durable**. All messages are published as **persistent** (delivery mode 2).
