# Developer Guide

## Local Development Setup

### Prerequisites

| Tool | Version | Install |
|---|---|---|
| Go | 1.22+ | https://go.dev/dl/ |
| Docker | 24+ | https://docs.docker.com/get-docker/ |
| Docker Compose | v2 | bundled with Docker Desktop |
| Make | any | `brew install make` |
| k6 | 0.50+ | https://k6.io/docs/get-started/installation/ |

### 1. Clone the repository

```bash
git clone https://gitlab.com/w11ga/event-driven-ecommerce.git
cd event-driven-ecommerce
```

### 2. Configure environment

```bash
cp .env.example .env
```

Key variables in `.env`:

```bash
POSTGRES_USER=ecom
POSTGRES_PASSWORD=ecom_secret
JWT_SECRET=dev-secret-change-in-production-min-32-chars
RABBITMQ_USER=guest
RABBITMQ_PASS=guest
REDIS_URL=redis://localhost:6379
```

### 3. Start infrastructure only (for local Go development)

```bash
docker compose -f docker-compose.dev.yml up -d
```

This starts Postgres (×4), Redis, and RabbitMQ only — services run as plain Go processes on your machine.

### 4. Run services locally

Each service is an independent Go module. In separate terminals:

```bash
# User service
cd services/user && go run ./cmd/main.go

# Product service
cd services/product && go run ./cmd/main.go

# Order service
cd services/order && go run ./cmd/main.go

# Payment service
cd services/payment && go run ./cmd/main.go

# Notification service
cd services/notification && go run ./cmd/main.go

# Gateway
cd services/gateway && go run ./cmd/main.go
```

Or use the Makefile shortcut:

```bash
make dev   # starts all services in background, tails logs
```

### 5. Full stack (Docker)

```bash
docker compose up -d     # start everything
docker compose logs -f   # tail all logs
docker compose down      # stop and remove containers
```

---

## Code Conventions

### Package structure (per service)

```
services/<name>/
├── cmd/main.go          # Entry point: wire deps, start server
├── go.mod               # Module declaration
├── Dockerfile
├── internal/
│   ├── handlers/        # HTTP handlers (request parsing, response writing)
│   ├── models/          # Domain types, errors, validation logic
│   ├── repository/      # DB access (pgx queries, no business logic)
│   ├── consumers/       # AMQP consumers (message parsing, idempotency)
│   ├── saga/            # Saga orchestrator (Order service only)
│   └── cache/           # Redis helpers (Product + User services)
└── migrations/
    └── 001_init.sql
```

### Naming conventions

- **Handlers**: named after the resource, e.g. `OrderHandler`, `AuthHandler`.
- **Repos**: `<Resource>Repo`, e.g. `OrderRepo`, `UserRepo`.
- **Errors**: package-level sentinel `var Err<Condition> = errors.New(...)`.
- **Events**: routing keys match the `events.go` constants exactly.
- **Tests**: file name `<thing>_test.go`, test name `Test<Subject>_<Scenario>`.

### Error handling

- Return meaningful sentinel errors from repositories.
- Handle errors at the handler layer — do not swallow them silently.
- Log errors with `zap.Error(err)` before returning HTTP 500.
- Never expose internal error messages directly to clients; use generic messages for 500s.

### Database access

- Use `pgx/v5` directly. No ORM.
- All queries live in `internal/repository/`. Handlers never touch `pgx` directly.
- Use `pgx.Tx` for transactions. Never commit partial writes.
- Queries must use parameterised placeholders (`$1`, `$2`, ...) — never string concatenation.

### Event publishing

```go
payload := events.OrderCreatedPayload{...}
evt := events.NewEvent(events.OrderCreated, order.ID, payload)
if err := mq.Publish(ctx, evt, events.OrderCreated); err != nil {
    // Log but don't fail the HTTP response — saga timeout will retry.
    logger.Error("publish failed", zap.Error(err))
}
```

---

## Adding a New Service

Follow these steps to add a service (example: `inventory`):

### 1. Create the module

```bash
mkdir -p services/inventory/cmd
mkdir -p services/inventory/internal/{handlers,models,repository,consumers}
mkdir -p services/inventory/migrations

cat > services/inventory/go.mod <<EOF
module gitlab.com/w11ga/event-driven-ecommerce/inventory

go 1.22

require (
    github.com/go-chi/chi/v5 v5.1.0
    gitlab.com/w11ga/event-driven-ecommerce/shared v0.0.0
    go.uber.org/zap v1.27.0
)

replace gitlab.com/w11ga/event-driven-ecommerce/shared => ../../shared
EOF
```

### 2. Define domain models

```
services/inventory/internal/models/inventory.go
services/inventory/internal/models/errors.go
```

### 3. Write the migration

```sql
-- services/inventory/migrations/001_init.sql
CREATE TABLE IF NOT EXISTS inventory_items (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    product_id  UUID NOT NULL UNIQUE,
    quantity    INT NOT NULL DEFAULT 0,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

### 4. Add event types (in `shared/events/events.go`)

```go
const (
    InventoryAdjusted = "inventory.adjusted"
)

type InventoryAdjustedPayload struct {
    ProductID string `json:"product_id"`
    Delta     int    `json:"delta"`
    Reason    string `json:"reason"`
}
```

### 5. Wire the service in `cmd/main.go`

Follow the pattern in any existing service's `cmd/main.go`:
- Load config from env.
- Connect to Postgres, Redis, RabbitMQ.
- Instantiate repo → handler → start HTTP server.
- Start consumers in goroutines.
- Use `shared/lifecycle` for graceful shutdown.

### 6. Add to docker-compose.yml

Copy the structure of any existing service block. Add a new Postgres database entry.

### 7. Register routes in the gateway

Add a new route group in `services/gateway/cmd/main.go`.

---

## Testing Instructions

### Running all tests

```bash
# From repo root
go test ./tests/unit/...         -v
go test ./tests/integration/...  -v -timeout 30s
go test ./tests/edge_cases/...   -v -race -timeout 30s
go test ./tests/idempotency/...  -v -race -timeout 30s
go test ./tests/resilience/...   -v -timeout 60s
go test ./tests/timeout/...      -v -timeout 30s
```

### Running service-level unit tests (if added per-service)

```bash
cd services/order && go test ./internal/... -v
```

### E2E tests (requires running stack)

```bash
docker compose up -d
sleep 30   # wait for services to be healthy

E2E_ENABLED=true go test ./tests/e2e/... -v -timeout 120s
```

### Load tests

```bash
# Install k6: https://k6.io/docs/get-started/installation/
k6 run tests/load/k6_order_flow.js

# Run with custom gateway URL
k6 run -e GATEWAY_URL=http://localhost:8080 tests/load/k6_order_flow.js
```

### Race detector

Always run unit and edge-case tests with `-race`:

```bash
go test ./tests/unit/ -race -v
go test ./tests/edge_cases/ -race -v
```

---

## Debugging Tips

### View RabbitMQ queues

Open the management UI at http://localhost:15672 (user: `guest`, pass: `guest`).

Useful views:
- **Queues** — message depth, consumer count, ack/nack rates.
- **Exchanges** — bound queues, routing key matching.
- **DLQ inspection** — messages in `*.dlq` queues indicate consumer failures.

### View Postgres data

```bash
docker exec -it <postgres-order-container> psql -U ecom -d orderdb

-- Check stuck sagas
SELECT * FROM saga_states WHERE status = 'PENDING' ORDER BY updated_at;

-- Check order status distribution
SELECT status, COUNT(*) FROM orders GROUP BY status;
```

### View Redis data

```bash
docker exec -it <redis-container> redis-cli

# Check idempotency keys
KEYS payment:idempotency:*

# Check product cache
KEYS product:*

# Check session blacklist
KEYS blacklist:*
```

### Structured logs

All services emit JSON logs. Parse with `jq`:

```bash
docker compose logs order | jq 'select(.level == "error")'
docker compose logs payment | jq 'select(.msg | contains("idempotency"))'
```

### Prometheus metrics

```bash
curl http://localhost:8083/metrics | grep saga
```

---

## Branching and PR Workflow

```
main          ← protected, production
  └─ develop  ← integration, protected
       └─ feature/MMDD-description   ← from develop
       └─ fix/MMDD-description       ← from develop
       └─ hotfix/P0-MMDD-description ← from main (emergencies only)
```

1. Branch from `develop`.
2. Write code + tests.
3. Run `go test ./...` and `-race` locally.
4. Open MR → `develop`.
5. CI must pass (lint, test, build).
6. Self-review minimum; peer review for auth or payment changes.
