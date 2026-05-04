<div align="center">

**Built by [BaoDev.studio](https://baodev.studio/)** — Senior Engineers + AI Agents

[![LinkedIn](https://img.shields.io/badge/LinkedIn-Rizky%20Wahyudi-0A66C2?logo=linkedin)](https://www.linkedin.com/in/rizky-wahyudi76/)
[![Portfolio](https://img.shields.io/badge/Portfolio-baodev.studio-000?logo=googlechrome&logoColor=white)](https://baodev.studio/)

</div>

---


# Event-Driven E-Commerce Platform

A production-grade, event-driven microservices e-commerce backend built with Go, RabbitMQ, PostgreSQL, and Redis. Demonstrates the Saga Orchestration pattern for distributed transactions across independently deployable services.

---

## Architecture Overview

```
                          ┌─────────────────────────────────────────────┐
                          │              API Gateway :8080               │
                          │     (JWT auth, rate limiting, routing)       │
                          └────┬──────────┬──────────┬───────────┬──────┘
                               │          │          │           │
                        ┌──────▼──┐  ┌────▼────┐  ┌─▼───────┐  ┌▼──────────┐
                        │  User   │  │ Product │  │  Order  │  │  Payment  │
                        │ :8081   │  │  :8082  │  │  :8083  │  │   :8084   │
                        └──┬──────┘  └────┬────┘  └──┬──────┘  └─────┬─────┘
                           │              │           │               │
                     ┌─────▼──────────────▼───────────▼───────────────▼──────┐
                     │                   RabbitMQ :5672                       │
                     │        (topic exchange: ecommerce.events)              │
                     └────────────────────────────────────────────────────────┘
                           │              │           │               │
                      ┌────▼───┐   ┌──────▼──┐  ┌────▼────┐   ┌─────▼──────┐
                      │Postgres│   │Postgres │  │Postgres │   │  Postgres  │
                      │ userdb │   │productdb│  │ orderdb │   │  paymentdb │
                      └────────┘   └─────────┘  └─────────┘   └────────────┘
                           │              │
                      ┌────▼──────────────▼──┐
                      │      Redis :6379      │
                      │ (sessions, cache,     │
                      │  idempotency keys)    │
                      └──────────────────────┘
                                    │
                          ┌─────────▼─────────┐
                          │  Notification :8085│
                          │  (email / push)    │
                          └────────────────────┘
```

### Key Design Decisions

- **Database-per-service**: each service owns its Postgres database; no cross-DB joins.
- **Event-driven communication**: services communicate exclusively through RabbitMQ domain events.
- **Saga Orchestration**: the Order service is the saga orchestrator; it drives the multi-step transaction and handles compensating transactions on failure.
- **Cache-aside**: the Product service uses Redis for read-through caching (5-minute TTL on products, 2-minute TTL on list pages).
- **Idempotent consumers**: all event consumers use a Redis-backed deduplication key to guard against duplicate deliveries.

---

## Quick Start

### Prerequisites

- Docker 24+ and Docker Compose v2
- GNU Make (optional)

### 1. Clone and configure

```bash
git clone https://gitlab.com/w11ga/event-driven-ecommerce.git
cd event-driven-ecommerce
cp .env.example .env
# Edit .env if you want to change credentials or ports.
```

### 2. Start the full stack

```bash
docker compose up -d
```

Wait ~30 seconds for all health checks to pass:

```bash
docker compose ps   # all services should show "healthy"
```

### 3. Verify health

```bash
curl http://localhost:8080/health
# {"status":"ok","services":{"user":"ok","product":"ok","order":"ok","payment":"ok"}}
```

### 4. Useful Make targets

```bash
make up          # docker compose up -d
make down        # docker compose down
make logs        # tail -f all service logs
make test-unit   # go test ./tests/unit/...
make test-int    # go test ./tests/integration/...
make test-e2e    # E2E_ENABLED=true go test ./tests/e2e/...
make migrate     # run all database migrations
make seed        # seed admin user + sample products
```

---

## API Examples

### Register a user

```bash
curl -X POST http://localhost:8080/api/v1/register \
  -H "Content-Type: application/json" \
  -d '{"email":"alice@example.com","password":"password123","name":"Alice"}'
```

Response `201 Created`:

```json
{
  "access_token": "eyJhbGci...",
  "refresh_token": "550e8400-...",
  "token_type": "Bearer",
  "expires_in": 900,
  "user": {
    "id": "018e...",
    "email": "alice@example.com",
    "name": "Alice",
    "role": "customer",
    "is_active": true
  }
}
```

### Login

```bash
curl -X POST http://localhost:8080/api/v1/login \
  -H "Content-Type: application/json" \
  -d '{"email":"alice@example.com","password":"password123"}'
```

### Browse products

```bash
curl "http://localhost:8080/api/v1/products?page=1&page_size=10&category=electronics"
```

### Create a product (admin only)

```bash
curl -X POST http://localhost:8080/api/v1/products \
  -H "Authorization: Bearer $ADMIN_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "name": "Wireless Headphones",
    "description": "Noise-cancelling over-ear headphones",
    "price": 149.99,
    "stock": 200,
    "category": "electronics"
  }'
```

### Place an order

```bash
export TOKEN="eyJhbGci..."

curl -X POST http://localhost:8080/api/v1/orders \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "items": [
      {"product_id": "018e...", "quantity": 2, "price": 149.99}
    ]
  }'
```

Response `201 Created` — order starts as `PENDING`. The saga runs asynchronously.

### Poll order status

```bash
curl http://localhost:8080/api/v1/orders/$ORDER_ID \
  -H "Authorization: Bearer $TOKEN"
```

```json
{
  "order": {
    "id": "...",
    "status": "CONFIRMED",
    "total_amount": 299.98
  },
  "saga_state": {
    "step": "ORDER_CONFIRM",
    "status": "COMPLETED"
  }
}
```

### Process a manual payment

```bash
curl -X POST http://localhost:8080/api/v1/payments \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "order_id": "...",
    "amount": 299.98,
    "payment_method": "CARD"
  }'
```

---

## Tech Stack

| Layer | Technology |
|---|---|
| Language | Go 1.22 |
| HTTP router | chi v5 |
| Message broker | RabbitMQ 3.13 (AMQP 0-9-1) |
| Primary database | PostgreSQL 16 |
| Cache / session store | Redis 7 |
| Auth | JWT (HS256) + opaque refresh tokens |
| Observability | Prometheus metrics, structured JSON logging (zap) |
| Containerisation | Docker + Docker Compose |
| Load testing | k6 |
| CI/CD | GitLab CI (`.gitlab-ci.yml`) |

---

## Service Ports

| Service | Internal port | Host port |
|---|---|---|
| API Gateway | 8080 | 8080 |
| User Service | 8081 | 8081 |
| Product Service | 8082 | 8082 |
| Order Service | 8083 | 8083 |
| Payment Service | 8084 | 8084 |
| Notification Service | 8085 | 8085 |
| RabbitMQ AMQP | 5672 | 5672 |
| RabbitMQ Management UI | 15672 | 15672 |
| PostgreSQL (user) | 5432 | 5433 |
| PostgreSQL (product) | 5432 | 5434 |
| PostgreSQL (order) | 5432 | 5435 |
| PostgreSQL (payment) | 5432 | 5436 |
| Redis | 6379 | 6379 |
| Prometheus | 9090 | 9090 |
| Grafana | 3000 | 3000 |

---

## Running Tests

```bash
# Unit tests (no external deps)
go test ./tests/unit/... -v

# Integration tests (in-memory, no external deps)
go test ./tests/integration/... -v -timeout 30s

# Edge case / race tests
go test ./tests/edge_cases/... -v -race -timeout 30s

# Idempotency tests
go test ./tests/idempotency/... -v -race -timeout 30s

# Timeout / saga sweep tests
go test ./tests/timeout/... -v -timeout 30s

# Resilience tests (in-memory crash simulation)
go test ./tests/resilience/... -v -timeout 60s

# End-to-end tests (requires running stack)
E2E_ENABLED=true go test ./tests/e2e/... -v -timeout 120s

# k6 load test (requires k6 installed + running stack)
k6 run tests/load/k6_order_flow.js
```

---

## Project Structure

```
.
├── services/
│   ├── gateway/          # API Gateway (routing, JWT validation, rate limiting)
│   ├── user/             # User registration, auth, profile
│   ├── product/          # Product CRUD, stock management, Redis cache
│   ├── order/            # Order management, Saga orchestrator
│   ├── payment/          # Payment processing, idempotency
│   └── notification/     # Email / push notifications
├── shared/
│   ├── broker/           # RabbitMQ client (publish, consume, retry, DLQ)
│   ├── events/           # Event type constants + payload structs
│   ├── middleware/        # JWT auth, CORS, rate limiting, logging
│   ├── resilience/        # Circuit breaker, self-heal
│   └── metrics/          # Prometheus instrumentation
├── infra/                # Nginx config, Prometheus/Grafana config
├── tests/
│   ├── unit/             # Handler + model unit tests
│   ├── integration/       # Saga integration tests
│   ├── e2e/              # Full HTTP end-to-end tests
│   ├── load/             # k6 load test scripts
│   ├── edge_cases/        # Race conditions, deleted products
│   ├── resilience/        # Crash recovery, broker disconnect
│   ├── idempotency/       # Event replay deduplication
│   └── timeout/          # Saga auto-cancellation
├── docker-compose.yml    # Development stack
├── docker-compose.prod.yml  # Production stack
├── Makefile
└── .env.example
```

---

## Bahasa Indonesia

### Tentang Proyek

Platform e-commerce berbasis event-driven microservices yang dibangun dengan Go, RabbitMQ, PostgreSQL, dan Redis. Mendemonstrasikan pola Saga Orchestration untuk transaksi terdistribusi lintas layanan yang dapat di-deploy secara independen.

### Fitur Utama

- **Saga Orchestration** — Koordinasi transaksi multi-service dengan rollback otomatis jika gagal.
- **Event Sourcing** — Setiap perubahan state tercatat sebagai event yang tidak dapat diubah.
- **CQRS** — Pemisahan command (write) dan query (read) untuk performa optimal.
- **Idempotent Consumers** — Proses event dengan aman tanpa duplikasi.
- **Dead Letter Queue** — Tangani message yang gagal diproses dengan retry strategy.
- **Circuit Breaker** — Cegah cascade failure antar layanan.

### Teknologi

Go, RabbitMQ, PostgreSQL, Redis, Docker, gRPC, Prometheus, Grafana

---

## License

This project is part of the [BaoDev.studio](https://baodev.studio/) portfolio. Source code is available for review and learning purposes.
