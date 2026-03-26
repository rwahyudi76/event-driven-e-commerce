# API Reference

Base URL (via API Gateway): `http://localhost:8080`

All API endpoints are prefixed with `/api/v1`.

## Authentication

Endpoints marked **Auth required** expect a JWT access token:

```
Authorization: Bearer <access_token>
```

Access tokens expire after **15 minutes**. Use the refresh endpoint to obtain a new pair.

Endpoints marked **Admin only** additionally require the JWT `role` claim to be `admin`.

---

## Error Format

All errors return JSON:

```json
{
  "error": "descriptive message"
}
```

Common HTTP status codes:

| Code | Meaning |
|---|---|
| 400 | Bad request — malformed JSON or missing required fields |
| 401 | Unauthorized — missing or invalid JWT |
| 403 | Forbidden — authenticated but insufficient role/ownership |
| 404 | Resource not found |
| 409 | Conflict — duplicate email or duplicate payment |
| 422 | Unprocessable entity — validation error |
| 429 | Rate limit exceeded |
| 500 | Internal server error |

---

## User Service

### POST /api/v1/register

Register a new customer account.

**Request**:

```json
{
  "email": "alice@example.com",
  "password": "password123",
  "name": "Alice"
}
```

| Field | Type | Required | Constraints |
|---|---|---|---|
| email | string | yes | valid email, unique |
| password | string | yes | min 8 characters |
| name | string | yes | non-empty |

**Response** `201 Created`:

```json
{
  "access_token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9...",
  "refresh_token": "550e8400-e29b-41d4-a716-446655440000",
  "token_type": "Bearer",
  "expires_in": 900,
  "user": {
    "id": "018e1234-...",
    "email": "alice@example.com",
    "name": "Alice",
    "role": "customer",
    "is_active": true,
    "created_at": "2026-03-01T10:00:00Z",
    "updated_at": "2026-03-01T10:00:00Z"
  }
}
```

**Errors**: `400` (validation), `409` (email taken)

---

### POST /api/v1/login

Authenticate and receive a token pair.

**Request**:

```json
{
  "email": "alice@example.com",
  "password": "password123"
}
```

**Response** `200 OK`: same as `/register` response.

**Errors**: `400` (validation), `401` (invalid credentials)

---

### POST /api/v1/refresh

Rotate refresh token and receive a new access token.

**Request**:

```json
{
  "refresh_token": "550e8400-e29b-41d4-a716-446655440000"
}
```

**Response** `200 OK`:

```json
{
  "access_token": "eyJhbGci...",
  "refresh_token": "6ba7b810-...",
  "token_type": "Bearer",
  "expires_in": 900
}
```

**Errors**: `401` (invalid/expired/revoked refresh token)

---

### POST /api/v1/logout

Revoke the provided refresh token (or all sessions if omitted).
**Auth required.**

**Request** (optional — omit to revoke all sessions):

```json
{
  "refresh_token": "550e8400-..."
}
```

**Response** `200 OK`:

```json
{"message": "logged out"}
```

---

### GET /api/v1/me

Get the authenticated user's profile.
**Auth required.**

**Response** `200 OK`:

```json
{
  "id": "018e...",
  "email": "alice@example.com",
  "name": "Alice",
  "role": "customer",
  "is_active": true,
  "created_at": "2026-03-01T10:00:00Z",
  "updated_at": "2026-03-01T10:00:00Z"
}
```

---

### PUT /api/v1/me

Update the authenticated user's profile. All fields optional.
**Auth required.**

**Request**:

```json
{
  "name": "Alice Smith",
  "email": "alice.smith@example.com"
}
```

**Response** `200 OK`: updated profile (same shape as GET /me).

**Errors**: `409` (new email already in use)

---

## Product Service

### GET /api/v1/products

List products with pagination and optional filters. No auth required.

**Query Parameters**:

| Parameter | Type | Default | Description |
|---|---|---|---|
| page | int | 1 | 1-based page number |
| page_size | int | 20 | Items per page (max 100) |
| category | string | — | Filter by category |
| search | string | — | Full-text search on name/description |

**Response** `200 OK`:

```json
{
  "data": [
    {
      "id": "018e...",
      "name": "Wireless Headphones",
      "description": "Noise-cancelling over-ear headphones",
      "price": 149.99,
      "stock": 200,
      "category": "electronics",
      "images": ["https://cdn.example.com/img/headphones.jpg"],
      "is_active": true,
      "created_at": "2026-01-15T08:00:00Z",
      "updated_at": "2026-03-01T10:00:00Z"
    }
  ],
  "page": 1,
  "page_size": 20,
  "total_count": 142
}
```

---

### GET /api/v1/products/:id

Get a single product. No auth required.

**Response** `200 OK`: single product object (same as element above).

**Errors**: `404` (not found)

---

### POST /api/v1/products

Create a product. **Admin only.**

**Request**:

```json
{
  "name": "Wireless Headphones",
  "description": "Noise-cancelling over-ear headphones",
  "price": 149.99,
  "stock": 200,
  "category": "electronics",
  "images": ["https://cdn.example.com/img/headphones.jpg"]
}
```

| Field | Type | Required | Constraints |
|---|---|---|---|
| name | string | yes | non-empty |
| price | float | yes | >= 0 |
| stock | int | no | default 0 |
| category | string | no | — |
| images | []string | no | — |

**Response** `201 Created`: created product object.

**Errors**: `400` (validation), `403` (not admin)

---

### PUT /api/v1/products/:id

Update a product. **Admin only.** All fields optional (null = unchanged).

**Request**:

```json
{
  "name": "Updated Name",
  "price": 129.99,
  "stock": 250
}
```

**Response** `200 OK`: updated product object.

**Errors**: `403` (not admin), `404` (not found)

---

### DELETE /api/v1/products/:id

Delete a product. **Admin only.**

**Response** `200 OK`:

```json
{"message": "deleted"}
```

**Errors**: `403` (not admin), `404` (not found)

---

## Order Service

### POST /api/v1/orders

Place a new order. Triggers the saga orchestration.
**Auth required.**

**Request**:

```json
{
  "items": [
    {
      "product_id": "018e...",
      "quantity": 2,
      "price": 149.99
    }
  ]
}
```

| Field | Constraints |
|---|---|
| items | min 1 element |
| items[].product_id | non-empty |
| items[].quantity | > 0 |
| items[].price | >= 0 |

**Response** `201 Created`:

```json
{
  "id": "018e...",
  "user_id": "018e...",
  "status": "PENDING",
  "total_amount": 299.98,
  "items": [
    {"product_id": "018e...", "quantity": 2, "price": 149.99}
  ],
  "created_at": "2026-03-01T10:00:00Z",
  "updated_at": "2026-03-01T10:00:00Z"
}
```

The order begins as `PENDING`. The status advances asynchronously through the saga.

**Errors**: `401` (unauthenticated), `422` (validation)

---

### GET /api/v1/orders

List all orders for the authenticated user.
**Auth required.**

**Response** `200 OK`:

```json
{
  "orders": [
    {
      "id": "018e...",
      "status": "CONFIRMED",
      "total_amount": 299.98,
      "created_at": "..."
    }
  ],
  "count": 1,
  "fetched_at": "2026-03-01T10:05:00Z"
}
```

---

### GET /api/v1/orders/:id

Get a single order with saga state.
**Auth required.** Returns `403` if the order belongs to a different user.

**Response** `200 OK`:

```json
{
  "order": {
    "id": "018e...",
    "user_id": "018e...",
    "status": "CONFIRMED",
    "total_amount": 299.98,
    "items": [...]
  },
  "saga_state": {
    "id": "018e...",
    "order_id": "018e...",
    "step": "ORDER_CONFIRM",
    "status": "COMPLETED",
    "created_at": "...",
    "updated_at": "..."
  }
}
```

**Order status values**: `PENDING`, `CONFIRMED`, `FAILED`, `COMPLETED`, `CANCELLED`, `TIMED_OUT`

**Saga step values**: `STOCK_RESERVE`, `PAYMENT_PROCESS`, `ORDER_CONFIRM`

**Saga status values**: `PENDING`, `COMPLETED`, `FAILED`

---

## Payment Service

### POST /api/v1/payments

Create a manual payment (alternative to the auto-triggered consumer path).
**Auth required.**

In the normal event-driven flow, payments are triggered automatically when the payment service consumes `product.stock_reserved`. Use this endpoint for manual or admin-triggered retries.

**Request**:

```json
{
  "order_id": "018e...",
  "amount": 299.98,
  "payment_method": "CARD"
}
```

**Payment methods**: `CARD`, `BANK_TRANSFER`, `WALLET`, `SIMULATED`

**Response** `201 Created`:

```json
{
  "id": "018e...",
  "order_id": "018e...",
  "amount": 299.98,
  "status": "PENDING",
  "payment_method": "CARD",
  "created_at": "..."
}
```

The payment is processed asynchronously (80% success simulation). The final status (`COMPLETED` or `FAILED`) triggers events consumed by the Order service.

**Errors**: `401`, `409` (payment already exists for this order), `422` (validation)

---

### GET /api/v1/payments/:order_id

Get the payment for a given order ID.
**Auth required.**

**Response** `200 OK`:

```json
{
  "id": "018e...",
  "order_id": "018e...",
  "amount": 299.98,
  "status": "COMPLETED",
  "transaction_id": "txn_abc123",
  "payment_method": "CARD",
  "created_at": "...",
  "updated_at": "..."
}
```

**Payment status values**: `PENDING`, `COMPLETED`, `FAILED`, `REFUNDED`

---

## Health Endpoints

Each service exposes `/health` (no auth required):

```bash
curl http://localhost:8081/health   # User service
curl http://localhost:8082/health   # Product service
curl http://localhost:8083/health   # Order service
curl http://localhost:8084/health   # Payment service
```

```json
{
  "status": "ok",
  "service": "user",
  "checks": {
    "postgres": "ok",
    "redis": "ok"
  },
  "timestamp": "2026-03-01T10:00:00Z"
}
```

## Metrics

Each service exposes Prometheus metrics at `/metrics`:

```bash
curl http://localhost:8081/metrics
```

Key metrics:

| Metric | Type | Description |
|---|---|---|
| `http_requests_total` | Counter | Total HTTP requests by method/path/status |
| `http_request_duration_seconds` | Histogram | Request latency |
| `rabbitmq_messages_published_total` | Counter | Events published |
| `rabbitmq_messages_consumed_total` | Counter | Events consumed |
| `rabbitmq_consumer_errors_total` | Counter | Consumer processing failures |
| `saga_duration_seconds` | Histogram | End-to-end saga latency |
| `saga_timeouts_total` | Counter | Sagas cancelled by timeout sweep |
