# Failure Scenarios

This document describes 12 failure scenarios, the expected system behaviour for each, and the recovery steps.

---

## Scenario 1: Payment Service Crash Mid-Saga

**Description**: The payment service crashes (OOM, kill signal, pod eviction) after receiving `product.stock_reserved` but before completing payment processing and publishing the outcome event.

**Expected behaviour**:
- The AMQP consumer is killed before calling `channel.Ack()`. RabbitMQ detects the closed TCP connection and re-queues the message (negative acknowledgement at the broker level).
- The order remains in `PENDING` status with saga step `PAYMENT_PROCESS`.
- On payment service restart, it picks up the re-queued `product.stock_reserved` message.
- The idempotency store (Redis key `payment:idempotency:{orderID}`) prevents double-processing if the crash occurred after the payment row was already created.

**Recovery steps**:
1. Payment service restarts automatically (Docker `restart: unless-stopped`).
2. Consumer resumes from the re-queued message.
3. If the payment was already persisted before the crash, the idempotency guard skips re-processing.
4. If the payment was not persisted, a new payment is created and processed.
5. No manual intervention required in most cases.

**Monitoring signal**: `rabbitmq_consumer_errors_total` spike; order count in `PAYMENT_PROCESS/PENDING` saga step > threshold.

---

## Scenario 2: RabbitMQ Node Failure (Single Node)

**Description**: The single RabbitMQ node crashes (disk full, kernel panic, Docker daemon restart).

**Expected behaviour**:
- All AMQP connections from producers and consumers are severed.
- Publishers (Order service, Product service, Payment service) receive connection errors when attempting to publish events.
- Consumers stop receiving messages.
- New orders can still be created (the HTTP response is sent before the saga is fully initialised) but the `order.created` publish will fail.
- Sagas that were in flight will eventually time out after 5 minutes and be auto-cancelled.

**Recovery steps**:
1. RabbitMQ restarts automatically. Durable queues and persistent messages survive the restart.
2. All service AMQP clients use the shared `broker.Client` which implements reconnect with exponential backoff.
3. Consumers resume from the last unacknowledged message position.
4. Orders that were stuck will be cancelled by the saga timeout checker.
5. Check the management UI for DLQ message counts after recovery.

**Mitigation for production**: use a 3-node RabbitMQ cluster with Quorum Queues — survives loss of 1 of 3 nodes with no downtime.

---

## Scenario 3: PostgreSQL Database Failure (Order DB)

**Description**: The Postgres instance hosting `orderdb` becomes unavailable (disk failure, network partition, container crash).

**Expected behaviour**:
- `GET /orders`, `POST /orders` return `500 Internal Server Error`.
- The saga orchestrator cannot update order/saga state — errors are logged, AMQP messages are nacked.
- RabbitMQ retries the nacked messages up to 3 times (with backoff). After 3 nacks, messages move to the DLQ.
- The gateway's `/health` endpoint returns degraded status for the order service.

**Recovery steps**:
1. Restore Postgres from backup or failover to a standby replica.
2. Once the DB is back, drain the DLQ: move messages back to their source queue for reprocessing.
3. Saga states in `PAYMENT_PROCESS/PENDING` will be retried when the order consumer recovers.
4. Use the saga timeout sweep to cancel any sagas that remained stuck for >5 minutes during the outage.

```bash
# Move DLQ messages back to source queue (RabbitMQ HTTP API)
curl -X POST http://localhost:15672/api/queues/%2F/order.created.dlq/get \
  -u guest:guest \
  -H "Content-Type: application/json" \
  -d '{"count": 100, "ack_mode": "reject_requeue_true"}'
```

---

## Scenario 4: Redis Failure (Product Cache / Session Store)

**Description**: Redis becomes unavailable.

**Expected behaviour**:
- Product Service: cache reads return errors; the service falls back to Postgres. Read latency increases but requests do not fail.
- User Service: refresh token lookups still work (tokens are stored in Postgres as well as Redis). The Redis blacklist is unavailable — revoked tokens may be valid for up to 15 minutes (access token TTL).
- Payment Service: idempotency checks against Redis fail. The `Check()` method logs the error and returns `(false, err)` — the caller proceeds with processing but logs the issue. This may result in duplicate payments if the same event is replayed while Redis is down. This is the accepted trade-off (availability over strict idempotency during Redis outage).

**Recovery steps**:
1. Redis restarts. RDB snapshot is loaded (all keys within the last `save` interval, default 5 minutes).
2. Cache is cold after restart — warm up with the top 1,000 products if needed.
3. No data loss in Postgres. Re-check DLQ for any payment events that may have been processed twice.

---

## Scenario 5: Network Partition Between Services

**Description**: A network partition isolates the Order service from the Product service (they can reach RabbitMQ but not each other directly).

**Expected behaviour**:
- Direct HTTP calls between services: none exist — all communication is async via RabbitMQ. This architecture is inherently partition-tolerant for normal flows.
- If the partition affects the Order service → RabbitMQ connection: same as Scenario 2 (partial).
- RabbitMQ continues buffering messages from the product service even if the order consumer is temporarily disconnected.

**Recovery steps**:
- Resolve the network partition. Services reconnect automatically.
- No message loss (durable queues).

---

## Scenario 6: Saga Timeout — Stuck Order

**Description**: A saga enters `PENDING` and never receives a completing event (e.g., the product service is slow, or a message was lost before the DLQ was configured).

**Expected behaviour**:
- The Order service runs `CheckTimeouts()` every 1 minute.
- After 5 minutes in `PENDING`, the saga is auto-cancelled.
- The order transitions to `TIMED_OUT`.
- `order.cancelled` is published with reason `"saga timed out after 5 minutes"`.
- Stock is released (if it was reserved) via the `order.cancelled` event.
- The user receives a cancellation notification.

**Recovery steps**:
- No manual intervention required.
- If the root cause was transient (e.g., brief RabbitMQ hiccup), the user can re-place the order.
- Investigate the DLQ for the original `order.created` message to understand why stock reservation failed.

---

## Scenario 7: Insufficient Stock Race Condition

**Description**: Two concurrent orders are placed for the same product when only 1 unit of stock remains.

**Expected behaviour**:
- Both `order.created` events are published to RabbitMQ.
- The product service consumer processes them sequentially (single-threaded per queue or using a mutex/`SELECT ... FOR UPDATE`).
- The first consumer to run executes `UPDATE products SET reserved = reserved + 1 WHERE id = $1 AND (stock - reserved) >= 1` — this is an atomic Postgres UPDATE that only succeeds if stock is available.
- The second consumer finds 0 available stock and publishes `product.stock_insufficient`.
- Order 1: continues through saga → `CONFIRMED`.
- Order 2: immediately cancelled, saga marked `FAILED`.

**Recovery steps**: none required — this is correct behaviour.

---

## Scenario 8: Duplicate Event Delivery (AMQP At-Least-Once)

**Description**: RabbitMQ re-delivers a message that was already processed (e.g., the consumer acked but the ack was lost in transit during a TCP blip).

**Expected behaviour**:
- For the payment consumer: the idempotency Redis key `payment:idempotency:{orderID}` is checked before processing. If the key exists, the message is silently acked and no duplicate payment is created.
- For the order consumer: the saga state update is idempotent — `UPDATE saga_states SET step = $1 WHERE order_id = $2 AND status != 'COMPLETED' AND status != 'FAILED'`. Completed/failed sagas are not mutated.
- For the product consumer: `reserveStock` uses a conditional Postgres UPDATE that is safe to re-run (the reserved counter does not increment if the saga is already confirmed/cancelled).

**Recovery steps**: none required — idempotency is built-in at every consumer.

---

## Scenario 9: JWT Secret Rotation

**Description**: The `JWT_SECRET` environment variable is changed (e.g., after a secret compromise).

**Expected behaviour**:
- All existing access tokens (15-minute TTL) signed with the old secret will fail validation immediately.
- All existing refresh tokens (7-day TTL) stored in Postgres are still valid records — they are opaque UUIDs, not JWTs. However, to use them, the user must call `/refresh`, which requires the old access token for the first call.
- Users will be logged out on their next API request and will need to re-authenticate.

**Recovery steps**:
1. Update `JWT_SECRET` in `.env` / secrets manager.
2. Restart all User service and Gateway instances (rolling restart is fine).
3. Optionally send a notification to users that they will need to re-login.
4. All refresh tokens in Postgres remain valid and will issue new JWTs signed with the new secret.

---

## Scenario 10: Deployment of a Breaking API Change

**Description**: A developer deploys a new version of the Order service that removes or renames a field in the `order.created` event payload, while the Product service is still on the old version.

**Expected behaviour**:
- If the missing field is optional and the product consumer handles missing fields gracefully: no failure.
- If the product consumer panics or logs an unmarshal error: message is nacked, retried 3 times, then moved to DLQ.
- New orders stop being confirmed (stuck at `STOCK_RESERVE/PENDING`).
- Saga timeout eventually cancels the stuck orders.

**Recovery steps**:
1. Roll back the Order service to the previous version (`docker compose up -d --no-deps order` with the old image).
2. Drain DLQ by re-queuing messages.
3. Implement the change in a backward-compatible way: use `events.Version` field to branch behaviour, or use optional fields.
4. Use the `shared/broker/versioning.go` consumer router for version-aware dispatch.

---

## Scenario 11: Payment Gateway Simulation Always Failing

**Description**: The internal random seed produces a run of failures (unlikely but possible), or the payment simulation code has a bug.

**Expected behaviour**:
- All sagas reach `PAYMENT_PROCESS/PENDING`, payment is created as `FAILED`, `payment.failed` is published.
- Order service cancels all orders.
- Product service releases all reserved stock.
- Users receive cancellation notifications.
- Error rate spike is visible in Prometheus: `payment_failed_total` increases sharply.

**Recovery steps**:
1. Check `payment_failed_total` Prometheus counter and payment logs.
2. If it is a code bug: roll back the payment service.
3. If it is intentional (testing): no action.
4. Notify users via support if the outage lasts > 10 minutes.

---

## Scenario 12: Full Service Outage (All Containers Down)

**Description**: Docker daemon crashes, server reboots, or `docker compose down` is run accidentally.

**Expected behaviour**:
- All requests return connection refused.
- In-flight AMQP messages that were not acked are re-queued on RabbitMQ restart (durable queues with persistent messages).
- All Postgres data is safe in named volumes.
- Redis data is safe in named volume (RDB snapshot within last 5 minutes may be lost if Redis crashed without flushing).

**Recovery steps**:

```bash
cd /opt/ecommerce
docker compose -f docker-compose.prod.yml up -d

# Monitor startup
docker compose logs -f --tail=50

# Verify all health checks pass
docker compose ps
curl http://localhost:8080/health
```

Expected recovery time: 30–60 seconds for all services to reach healthy state.

After recovery:
1. Check DLQ message counts in RabbitMQ management UI.
2. Re-queue any DLQ messages to their source queues.
3. Run a quick smoke test: place a test order and verify it reaches `CONFIRMED`.
4. Check the saga timeout sweep log for any orders that were auto-cancelled during the outage.

---

## Incident Response Checklist

For any production incident:

1. **Identify**: check Prometheus dashboards for error rate, latency, and queue depth spikes.
2. **Contain**: if a service is causing cascading failures, scale it down temporarily (`docker compose stop <service>`).
3. **Diagnose**: `docker compose logs <service> | jq 'select(.level == "error")'`
4. **Recover**: restart the failing service, drain DLQ, verify health checks.
5. **Verify**: place a test order end-to-end; confirm all saga steps complete.
6. **Post-mortem**: document the root cause, timeline, and corrective actions.
