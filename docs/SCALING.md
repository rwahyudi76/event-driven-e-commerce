# Scaling Guide — 10,000+ Concurrent Users

This document describes how to scale the platform horizontally and vertically to handle 10,000+ concurrent users with sub-2-second p95 latency.

---

## Current Baseline (Single Node)

| Metric | Value |
|---|---|
| Concurrent users | ~200 |
| Order throughput | ~50 orders/second |
| p95 response time | <500ms |
| Infrastructure cost | ~$80/month |

---

## Target at 10k+ Users

| Metric | Target |
|---|---|
| Concurrent users | 10,000+ |
| Order throughput | 500+ orders/second |
| p95 response time | <2,000ms |
| Error rate | <1% |
| Availability | 99.9% (8.7 hours downtime/year) |

---

## Service Replicas

Each application service is stateless and can scale horizontally by adding replicas behind a load balancer.

### Recommended replica counts at 10k users

| Service | Replicas | CPU/replica | RAM/replica | Rationale |
|---|---|---|---|---|
| API Gateway | 3 | 0.5 core | 128 MB | High fan-out, lightweight proxy |
| User Service | 3 | 0.5 core | 256 MB | Auth is CPU-bound (bcrypt); bcrypt cost stays at DefaultCost |
| Product Service | 5 | 0.5 core | 512 MB | High read volume; Redis absorbs most reads |
| Order Service | 5 | 1 core | 512 MB | Saga orchestration is logic-heavy |
| Payment Service | 3 | 0.5 core | 256 MB | Bottleneck is the payment gateway, not compute |
| Notification Service | 2 | 0.25 core | 128 MB | Low volume |

Total: ~24 container instances.

### Load balancing

Use Nginx `upstream` with `least_conn` (fewest active connections) instead of round-robin for more even distribution under variable request durations:

```nginx
upstream order_service {
    least_conn;
    server order_1:8083;
    server order_2:8083;
    server order_3:8083;
    server order_4:8083;
    server order_5:8083;
    keepalive 32;
}
```

---

## RabbitMQ Cluster

A single RabbitMQ node becomes a bottleneck above ~10k messages/second. For 10k users:

### 3-node cluster (minimum HA)

```yaml
# docker-compose.prod.yml
rabbitmq-1:
  image: rabbitmq:3.13-management
  hostname: rabbitmq-1
  environment:
    RABBITMQ_ERLANG_COOKIE: "shared-erlang-cookie"
    RABBITMQ_DEFAULT_USER: ecom
    RABBITMQ_DEFAULT_PASS: ${RABBITMQ_PASS}

rabbitmq-2:
  image: rabbitmq:3.13-management
  hostname: rabbitmq-2
  environment:
    RABBITMQ_ERLANG_COOKIE: "shared-erlang-cookie"
  depends_on: [rabbitmq-1]

rabbitmq-3:
  image: rabbitmq:3.13-management
  hostname: rabbitmq-3
  environment:
    RABBITMQ_ERLANG_COOKIE: "shared-erlang-cookie"
  depends_on: [rabbitmq-1]
```

**Join nodes to the cluster** (run after start):

```bash
docker exec rabbitmq-2 rabbitmqctl stop_app
docker exec rabbitmq-2 rabbitmqctl join_cluster rabbit@rabbitmq-1
docker exec rabbitmq-2 rabbitmqctl start_app

docker exec rabbitmq-3 rabbitmqctl stop_app
docker exec rabbitmq-3 rabbitmqctl join_cluster rabbit@rabbitmq-1
docker exec rabbitmq-3 rabbitmqctl start_app
```

**Enable Quorum Queues** (durable, replicated) for critical queues:

```bash
rabbitmqctl set_policy ha-quorum "^order\." \
    '{"queue-type": "quorum"}' \
    --apply-to queues
```

### RabbitMQ capacity at 10k users

Assuming 1 order per active user per 10 seconds: ~1,000 orders/second.
Each order triggers ~7 events → ~7,000 messages/second.
A 3-node RabbitMQ cluster handles 20,000–50,000 messages/second comfortably.

---

## Redis Cluster

A single Redis node handles ~100,000 ops/second (reads are much higher than writes). For 10k users with heavy product browsing, Redis cluster distributes the keyspace across shards.

### 6-node Redis Cluster (3 primary, 3 replica)

```bash
# Start 6 Redis nodes (ports 7001–7006)
for port in 7001 7002 7003 7004 7005 7006; do
  docker run -d \
    --name redis-$port \
    --net redis-net \
    redis:7-alpine \
    redis-server --port $port \
               --cluster-enabled yes \
               --cluster-config-file nodes-$port.conf \
               --cluster-node-timeout 5000 \
               --appendonly yes
done

# Create the cluster
redis-cli --cluster create \
  redis-7001:7001 redis-7002:7002 redis-7003:7003 \
  redis-7004:7004 redis-7005:7005 redis-7006:7006 \
  --cluster-replicas 1
```

**Application change**: update Redis client to use cluster mode:

```go
rdb := redis.NewClusterClient(&redis.ClusterOptions{
    Addrs: []string{
        "redis-7001:7001",
        "redis-7002:7002",
        "redis-7003:7003",
    },
    Password: os.Getenv("REDIS_PASSWORD"),
})
```

### Redis memory sizing

| Key type | Avg size | Count at 10k users | Total |
|---|---|---|---|
| Product cache | 2 KB | 10,000 products | 20 MB |
| List cache | 5 KB | 500 pages | 2.5 MB |
| Session tokens | 100 B | 50,000 active sessions | 5 MB |
| Idempotency keys | 50 B | 100,000 orders/day | 5 MB |
| Total | | | ~35 MB per node |

A 256 MB Redis node (or cluster) is sufficient for 10k users.

---

## Database Connection Pooling

### The problem

Each service pod opens its own Postgres connection pool. With 5 Order Service replicas each holding 25 connections: 125 connections to one Postgres instance. Postgres default max is 100.

### Solution: PgBouncer per database

```yaml
pgbouncer-order:
  image: pgbouncer/pgbouncer:1.22
  environment:
    DATABASES_HOST: postgres-order
    DATABASES_PORT: 5432
    DATABASES_DBNAME: orderdb
    DATABASES_USER: ecom
    DATABASES_PASSWORD: ${POSTGRES_PASSWORD}
    PGBOUNCER_POOL_MODE: transaction
    PGBOUNCER_MAX_CLIENT_CONN: 1000
    PGBOUNCER_DEFAULT_POOL_SIZE: 25
    PGBOUNCER_MIN_POOL_SIZE: 5
  ports:
    - "6435:5432"
```

Update the service `DATABASE_URL` to point at PgBouncer:

```
DATABASE_URL=postgres://ecom:${POSTGRES_PASSWORD}@pgbouncer-order:5432/orderdb
```

### Recommended Postgres connection settings per service (via PgBouncer)

| Service | Pool size | Max client conn | Pool mode |
|---|---|---|---|
| User | 10 | 200 | transaction |
| Product | 20 | 500 | transaction |
| Order | 25 | 500 | transaction |
| Payment | 10 | 200 | transaction |

### Postgres `max_connections`

Set in `postgresql.conf`:

```
max_connections = 200
shared_buffers = 2GB
effective_cache_size = 6GB
work_mem = 64MB
maintenance_work_mem = 256MB
```

---

## Key Database Indexes for Scale

Ensure these indexes exist before going to 10k users:

```sql
-- Orders: user listing (GET /orders)
CREATE INDEX CONCURRENTLY idx_orders_user_id ON orders(user_id);

-- Orders: timeout sweep (every minute)
CREATE INDEX CONCURRENTLY idx_saga_states_status_updated ON saga_states(status, updated_at)
    WHERE status = 'PENDING';

-- Products: list with category filter
CREATE INDEX CONCURRENTLY idx_products_category ON products(category) WHERE is_active = true;

-- Products: search (if using LIKE)
CREATE INDEX CONCURRENTLY idx_products_name_trgm ON products USING gin(name gin_trgm_ops);

-- Payments: idempotency check
CREATE UNIQUE INDEX CONCURRENTLY idx_payments_order_id ON payments(order_id);

-- Refresh tokens: lookup
CREATE INDEX CONCURRENTLY idx_refresh_tokens_hash ON refresh_tokens(token_hash);
```

---

## Application-Level Optimisations

### 1. Product cache warm-up

On startup, pre-warm the top 1,000 products into Redis to avoid cold-start cache miss spikes:

```go
func warmupCache(ctx context.Context, repo *repository.ProductRepo, cache *cache.ProductCache) {
    products, _, _ := repo.List(ctx, 0, 1000, "", "")
    for _, p := range products {
        cache.Set(ctx, cache.ProductKey(p.ID), p)
    }
}
```

### 2. Order listing pagination

Enforce a maximum page size and add cursor-based pagination for large datasets:

```sql
-- Cursor-based (faster than OFFSET for large datasets)
SELECT * FROM orders
WHERE user_id = $1 AND id < $2   -- cursor = last seen ID
ORDER BY id DESC
LIMIT 20;
```

### 3. Batch stock reservation

For orders with many line items, batch the Postgres UPDATE into a single query using `unnest`:

```sql
UPDATE products AS p
SET reserved = p.reserved + v.qty
FROM unnest($1::uuid[], $2::int[]) AS v(id, qty)
WHERE p.id = v.id AND (p.stock - p.reserved) >= v.qty;
```

### 4. JWT validation caching

The gateway validates the JWT signature on every request. Cache the public key (or secret) in memory — avoid re-reading from env on every request. This is already the case since `jwtSecret` is stored in the handler struct.

---

## Cost Estimation (AWS / DigitalOcean)

### DigitalOcean Droplets at 10k users

| Component | Size | Count | Monthly cost |
|---|---|---|---|
| App servers (Go services) | 4 vCPU / 8 GB | 3 | $216 |
| Postgres (Managed DB) | 4 vCPU / 8 GB | 4 DBs | $400 |
| RabbitMQ (3-node cluster) | 2 vCPU / 4 GB | 3 | $144 |
| Redis (Managed) | 1 GB | 1 cluster | $15 |
| Load Balancer | — | 1 | $12 |
| Nginx (included in app servers) | — | — | — |
| Storage (volumes) | 100 GB SSD | 4 | $40 |
| **Total** | | | **~$827/month** |

### AWS at 10k users (alternative)

| Component | Service | Monthly cost |
|---|---|---|
| App servers | ECS Fargate (24 tasks) | ~$300 |
| Postgres | RDS PostgreSQL Multi-AZ | ~$600 |
| RabbitMQ | Amazon MQ 3-broker | ~$300 |
| Redis | ElastiCache Cluster | ~$150 |
| Load balancer | ALB | ~$20 |
| Data transfer | — | ~$50 |
| **Total** | | **~$1,420/month** |

---

## Scaling Checklist

Before going live at 10k users, verify:

- [ ] All services have `deploy.replicas >= 2`
- [ ] Nginx `least_conn` upstream configured
- [ ] PgBouncer in front of all Postgres instances
- [ ] Connection pool sizes tuned per service
- [ ] Redis Cluster enabled (or Managed Redis with replication)
- [ ] RabbitMQ 3-node cluster with Quorum Queues
- [ ] All critical DB indexes created (`CONCURRENTLY`)
- [ ] Cache warm-up on service startup
- [ ] Prometheus + Grafana dashboards set up
- [ ] Alertmanager rules for error rate, DLQ growth, saga timeouts
- [ ] Load test run (`k6 run tests/load/k6_order_flow.js`) with 2000 VUs passing all thresholds
- [ ] Postgres `max_connections` and `shared_buffers` tuned
- [ ] RabbitMQ prefetch count set to 10 per consumer to prevent overloading slow consumers
- [ ] Health check endpoints verified from external uptime monitor
