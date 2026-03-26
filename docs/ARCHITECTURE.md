# Architecture

## System Topology

The platform is composed of six independently deployable services plus shared infrastructure.

```
┌──────────────────────────────────────────────────────────────────┐
│                        Internet / Client                          │
└──────────────────────────────┬───────────────────────────────────┘
                               │  HTTPS
                        ┌──────▼──────┐
                        │    Nginx    │   TLS termination,
                        │  :443/80   │   static file serving
                        └──────┬──────┘
                               │  HTTP/1.1
                        ┌──────▼──────┐
                        │ API Gateway │   JWT validation,
                        │   :8080    │   rate limiting (100 req/s),
                        └──┬──┬──┬──┬─┘   correlation-ID injection,
                           │  │  │  │     internal-auth header
              ┌────────────┘  │  │  └──────────────┐
              │         ┌─────┘  └─────┐            │
       ┌──────▼──┐  ┌───▼─────┐  ┌────▼────┐  ┌────▼──────┐
       │  User   │  │ Product │  │  Order  │  │  Payment  │
       │  :8081  │  │  :8082  │  │  :8083  │  │   :8084   │
       └──┬──────┘  └────┬────┘  └──┬──────┘  └─────┬─────┘
          │  Postgres    │          │                │
          │  userdb      │          │                │
          │         Postgres   Postgres          Postgres
          │         productdb  orderdb           paymentdb
          │              │          │                │
          └──────────────┴────┬─────┴────────────────┘
                              │
                       ┌──────▼──────┐
                       │  RabbitMQ   │   topic exchange
                       │   :5672    │   "ecommerce.events"
                       └──────┬──────┘
                              │
                   ┌──────────▼───────────┐
                   │  Notification :8085  │  email / push
                   └──────────────────────┘

                   ┌──────────────────────┐
                   │    Redis :6379       │  sessions, product cache,
                   └──────────────────────┘  idempotency keys
```

---

## Service Responsibilities

| Service | Responsibility | DB | Publishes | Consumes |
|---|---|---|---|---|
| Gateway | Auth, routing, rate limiting | — | — | — |
| User | Registration, login, JWT, refresh tokens, profiles | `userdb` | — | — |
| Product | Catalog CRUD, stock reservation/release, Redis cache | `productdb` | `product.stock_reserved`, `product.stock_insufficient`, `product.stock_released` | `order.created`, `order.cancelled` |
| Order | Order lifecycle, **Saga Orchestrator** | `orderdb` | `order.created`, `order.confirmed`, `order.cancelled` | `product.stock_reserved`, `product.stock_insufficient`, `payment.completed`, `payment.failed` |
| Payment | Payment processing (simulated), idempotency | `paymentdb` | `payment.completed`, `payment.failed` | `product.stock_reserved` |
| Notification | Email/push fan-out | — | `notification.sent` | `order.confirmed`, `order.cancelled` |

---

## Event Flow — Happy Path

```
Customer             Gateway         Order Svc          Product Svc       Payment Svc
    │                   │                │                   │                 │
    │  POST /orders     │                │                   │                 │
    │──────────────────►│                │                   │                 │
    │                   │  POST /orders  │                   │                 │
    │                   │───────────────►│                   │                 │
    │                   │                │ INSERT order(PENDING)               │
    │                   │                │ INSERT saga(STOCK_RESERVE/PENDING)  │
    │                   │                │──[order.created]──►│                │
    │                   │  201 Created   │                   │ reserve stock   │
    │◄──────────────────│◄───────────────│                   │──[stock_reserved]►│
    │  {status:PENDING} │                │                   │                 │
    │                   │                │◄──[stock_reserved]─┤                │
    │                   │                │ UPDATE saga(PAYMENT_PROCESS/PENDING)│
    │                   │                │                   │◄──[stock_reserved]
    │                   │                │                   │                 │ process payment
    │                   │                │                   │                 │ (80% success)
    │                   │                │◄──────────────────────[payment.completed]
    │                   │                │ UPDATE order(CONFIRMED)             │
    │                   │                │ UPDATE saga(ORDER_CONFIRM/COMPLETED)│
    │                   │                │──[order.confirmed]─────────────────►│
    │                   │                │                                     │
    │  GET /orders/:id  │                │                                     │
    │──────────────────►│───────────────►│                                     │
    │◄──────────────────│◄───────────────│                                     │
    │  {status:CONFIRMED}                │                                     │
```

---

## Event Flow — Failure Path (Payment Failed)

```
Order Svc          Product Svc       Payment Svc        Notification Svc
    │                   │                 │                    │
    │──[order.created]──►│                │                    │
    │                   │──[stock_reserved]►│                  │
    │◄──[stock_reserved]─┤                │                    │
    │ (saga: PAYMENT_PROCESS)             │                    │
    │                   │◄──[stock_reserved]                   │
    │                   │                 │ payment FAILS      │
    │◄──────────────────────[payment.failed]                   │
    │ UPDATE order → CANCELLED            │                    │
    │ UPDATE saga  → FAILED               │                    │
    │──[order.cancelled]─────────────────────────────────────►│
    │                   │◄──[order.cancelled]                  │ send cancellation email
    │                   │ release reserved stock               │
    │                   │──[stock_released]──►│                │
```

---

## Saga Sequence Diagram

```
       ┌─────────┐    ┌─────────┐    ┌─────────┐    ┌─────────┐
       │  HTTP   │    │  Order  │    │ Product │    │ Payment │
       │ Client  │    │  Saga   │    │  Svc    │    │   Svc   │
       └────┬────┘    └────┬────┘    └────┬────┘    └────┬────┘
            │              │              │               │
    POST /orders            │              │               │
            │──────────────►│              │               │
            │    201 (PENDING)             │               │
            │◄──────────────│              │               │
            │         order.created        │               │
            │               │─────────────►│               │
            │               │  stock_reserved OR           │
            │               │  stock_insufficient          │
            │               │◄─────────────│               │
            │         [if reserved]        │               │
            │               │  stock_reserved              │
            │               │──────────────────────────────►│
            │               │         payment.completed     │
            │               │  OR     payment.failed        │
            │               │◄──────────────────────────────│
            │         [if completed]       │               │
            │               │ UPDATE order CONFIRMED        │
            │               │ PUBLISH order.confirmed       │
            │               │              │               │
    GET /orders/:id          │              │               │
            │──────────────►│              │               │
            │ {status:CONFIRMED,           │               │
            │  saga:{step:ORDER_CONFIRM,   │               │
            │        status:COMPLETED}}    │               │
            │◄──────────────│              │               │
```

---

## Database-per-Service

Each service has an isolated Postgres database. No service reads another's database directly. All cross-service data access is through events or HTTP calls through the gateway.

| Database | Tables |
|---|---|
| `userdb` | `users`, `refresh_tokens` |
| `productdb` | `products`, `inventory_logs` |
| `orderdb` | `orders`, `order_items`, `saga_states` |
| `paymentdb` | `payments` |

---

## Communication Patterns

### Synchronous (HTTP)
- **Client → Gateway → Service**: all user-facing API calls.
- **Service → Service**: not used. All inter-service communication is asynchronous.

### Asynchronous (RabbitMQ)
- **Exchange type**: `topic`
- **Exchange name**: `ecommerce.events`
- **Routing key**: same as event type (e.g. `order.created`)
- **Queue binding**: each service declares its own queue and binds with routing key patterns.
- **Durability**: all queues and exchanges are durable. Messages are persistent.
- **DLQ**: each queue has a corresponding dead-letter queue (`*.dlq`) for failed messages after 3 retries.

### Cache-aside (Redis)
- Product service reads: check Redis first, on miss fetch from Postgres and cache.
- Product writes: invalidate affected keys.
- User sessions: refresh token hashes stored in Redis with 7-day TTL.
- Payment idempotency: order IDs stored in Redis with 24-hour TTL after first processing.

---

## Resilience Patterns

| Pattern | Where | Configuration |
|---|---|---|
| Retry with backoff | RabbitMQ consumer | 3 attempts, exponential backoff |
| Dead-letter queue | All consumers | After 3 nacks |
| Circuit breaker | Shared library | 5 failures/10s → open for 30s |
| Idempotent consumer | Payment consumer | Redis key: `payment:idempotency:{orderID}` |
| Saga timeout | Order service | 5 minutes; swept every 1 minute |
| Graceful shutdown | All services | SIGTERM → drain in-flight requests → close connections |
| Health checks | All services | `GET /health` — Postgres + Redis + RabbitMQ |
