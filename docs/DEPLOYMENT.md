# Deployment Guide

## Overview

The platform is containerised and orchestrated with Docker Compose. The production compose file (`docker-compose.prod.yml`) includes Nginx as a reverse proxy and uses resource limits, restart policies, and named volumes for data persistence.

---

## Production Docker Deployment

### 1. Server requirements

| Resource | Minimum | Recommended |
|---|---|---|
| CPU | 4 cores | 8 cores |
| RAM | 8 GB | 16 GB |
| Disk | 50 GB SSD | 100 GB SSD |
| OS | Ubuntu 22.04 LTS | Ubuntu 22.04 LTS |

### 2. Install Docker

```bash
curl -fsSL https://get.docker.com | sudo sh
sudo usermod -aG docker $USER
```

### 3. Clone and configure

```bash
git clone https://gitlab.com/w11ga/event-driven-ecommerce.git /opt/ecommerce
cd /opt/ecommerce

# Create production .env — NEVER commit this file.
cp .env.example .env.prod
nano .env.prod
```

Production `.env.prod` — set strong values for:

```bash
POSTGRES_USER=ecom_prod
POSTGRES_PASSWORD=<strong-32-char-random-password>
JWT_SECRET=<strong-64-char-random-secret>
RABBITMQ_USER=ecom_prod
RABBITMQ_PASS=<strong-password>
REDIS_PASSWORD=<strong-password>
ALLOWED_ORIGINS=https://yourdomain.com
```

### 4. Deploy

```bash
cd /opt/ecommerce
docker compose -f docker-compose.prod.yml --env-file .env.prod up -d

# Verify all containers are healthy.
docker compose -f docker-compose.prod.yml ps
```

### 5. Run migrations

Migrations are applied automatically via `docker-entrypoint-initdb.d` on the first Postgres startup. For subsequent schema changes:

```bash
docker exec <postgres-order-container> \
  psql -U $POSTGRES_USER -d orderdb \
  -f /migrations/002_add_index.sql
```

---

## Nginx Configuration

Nginx sits in front of the API Gateway as a TLS-terminating reverse proxy. Configuration is in `infra/nginx/nginx.conf`.

### Key settings

```nginx
upstream api_gateway {
    server gateway:8080;
    keepalive 32;
}

server {
    listen 443 ssl http2;
    server_name api.yourdomain.com;

    ssl_certificate     /etc/nginx/ssl/fullchain.pem;
    ssl_certificate_key /etc/nginx/ssl/privkey.pem;
    ssl_protocols       TLSv1.2 TLSv1.3;

    # Security headers
    add_header X-Frame-Options DENY;
    add_header X-Content-Type-Options nosniff;
    add_header Strict-Transport-Security "max-age=31536000; includeSubDomains";

    location /api/ {
        proxy_pass          http://api_gateway;
        proxy_http_version  1.1;
        proxy_set_header    Connection "";
        proxy_set_header    Host $host;
        proxy_set_header    X-Real-IP $remote_addr;
        proxy_set_header    X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header    X-Forwarded-Proto $scheme;
        proxy_read_timeout  60s;
        proxy_connect_timeout 10s;
    }

    location /health {
        proxy_pass http://api_gateway/health;
        access_log off;
    }
}
```

### TLS certificate (Let's Encrypt)

```bash
# Install certbot
sudo apt install certbot python3-certbot-nginx

# Obtain certificate
sudo certbot certonly --standalone -d api.yourdomain.com

# Auto-renew (runs twice daily)
sudo systemctl enable certbot.timer
```

Copy certificates to the `infra/nginx/ssl/` directory and mount them into the Nginx container.

---

## Environment Variables Reference

| Variable | Service | Description | Example |
|---|---|---|---|
| `POSTGRES_USER` | All | DB username | `ecom` |
| `POSTGRES_PASSWORD` | All | DB password | `secret` |
| `JWT_SECRET` | User, Gateway | HS256 signing key (min 32 chars) | `my-secret-key` |
| `JWT_ISSUER` | User, Gateway | JWT `iss` claim | `ecom-platform` |
| `RABBITMQ_URL` | All | AMQP connection URL | `amqp://guest:guest@rabbitmq:5672/` |
| `REDIS_URL` | User, Product, Payment | Redis connection URL | `redis://redis:6379` |
| `REDIS_PASSWORD` | User, Product, Payment | Redis password (if set) | — |
| `PORT` | All | HTTP listen port | `8081` |
| `LOG_LEVEL` | All | `debug`, `info`, `warn`, `error` | `info` |
| `ALLOWED_ORIGINS` | Gateway | CORS allowed origins | `https://app.yourdomain.com` |
| `RATE_LIMIT` | Gateway | Max requests/second per IP | `100` |
| `INTERNAL_API_KEY` | All | Internal service-to-service auth header | `secret-internal-key` |

---

## Scaling Guide

### Horizontal scaling of application services

Each service is stateless (state is in Postgres, Redis, or RabbitMQ). To scale horizontally, increase the `deploy.replicas` in the compose file or use a container orchestrator.

```yaml
# docker-compose.prod.yml
services:
  order:
    image: registry.gitlab.com/w11ga/event-driven-ecommerce/order:latest
    deploy:
      replicas: 3          # 3 instances
      resources:
        limits:
          cpus: '0.5'
          memory: 256M
```

With multiple replicas, load is distributed via Nginx upstream round-robin. RabbitMQ consumers compete for messages — each message is delivered to exactly one consumer instance (correct behaviour for deduplication).

### Scaling Postgres

For production workloads with >1,000 concurrent users, consider:

1. **Read replicas**: use pgBouncer or `pgx` connection pooling + read replicas for read-heavy services (Product).
2. **Connection pooling**: add PgBouncer in front of each Postgres instance.

```
App → PgBouncer (port 6432) → Postgres (port 5432)
```

PgBouncer config:
```ini
[databases]
orderdb = host=postgres-order port=5432 dbname=orderdb

[pgbouncer]
pool_mode = transaction
max_client_conn = 1000
default_pool_size = 20
```

### Scaling Redis

For session + cache requirements over 10k concurrent users:
- Use Redis Cluster (6 nodes minimum: 3 primary, 3 replica).
- Or use a managed Redis service (AWS ElastiCache, Redis Cloud).

---

## Monitoring Setup

### Prometheus

Prometheus scrapes `/metrics` from each service every 15 seconds. Config in `infra/prometheus/prometheus.yml`:

```yaml
scrape_configs:
  - job_name: user-service
    static_configs:
      - targets: ['user:8081']

  - job_name: product-service
    static_configs:
      - targets: ['product:8082']

  - job_name: order-service
    static_configs:
      - targets: ['order:8083']

  - job_name: payment-service
    static_configs:
      - targets: ['payment:8084']
```

### Grafana

Access Grafana at http://localhost:3000 (default user: `admin`, password: `admin`).

Pre-built dashboards (import from `infra/grafana/dashboards/`):

| Dashboard | Panels |
|---|---|
| Service Overview | Request rate, latency p50/p95/p99, error rate per service |
| Saga Metrics | Saga completion rate, average saga duration, timeout count |
| RabbitMQ | Queue depth, consumer throughput, DLQ count |
| Database | Connection pool usage, query latency per service |

### Alerts (Prometheus Alertmanager)

Example alerts configured in `infra/prometheus/alerts.yml`:

```yaml
groups:
  - name: platform
    rules:
      - alert: HighErrorRate
        expr: rate(http_requests_total{status=~"5.."}[5m]) > 0.05
        for: 2m
        labels:
          severity: critical
        annotations:
          summary: "Error rate > 5% on {{ $labels.job }}"

      - alert: SagaTimeoutSpike
        expr: increase(saga_timeouts_total[5m]) > 10
        for: 1m
        labels:
          severity: warning
        annotations:
          summary: "Saga timeouts spiking"

      - alert: RabbitMQDLQGrowing
        expr: rabbitmq_queue_messages{queue=~".*dlq"} > 50
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "DLQ growing on {{ $labels.queue }}"
```

---

## CI/CD Pipeline

The `.gitlab-ci.yml` defines the following stages:

| Stage | Jobs | Description |
|---|---|---|
| `test` | `unit-tests`, `integration-tests`, `lint` | Run tests, golangci-lint |
| `build` | `build-images` | Build Docker images, push to GitLab Container Registry |
| `deploy-staging` | `deploy-staging` | `docker compose up -d` on staging server (SSH) |
| `e2e` | `e2e-tests` | `E2E_ENABLED=true go test ./tests/e2e/...` against staging |
| `deploy-prod` | `deploy-prod` | Manual trigger — deploy to production |

### Deployment via SSH

The CI runner uses an SSH key stored in GitLab CI/CD variables (`SSH_PRIVATE_KEY`) to SSH into the production server and run:

```bash
cd /opt/ecommerce
git pull origin main
docker compose -f docker-compose.prod.yml pull
docker compose -f docker-compose.prod.yml up -d --no-deps --build
```

---

## Health Check URLs

Monitor these endpoints from your uptime tool (e.g. UptimeRobot, Pingdom):

```
GET https://api.yourdomain.com/health
GET https://api.yourdomain.com/api/v1/products  (should return 200, no auth)
```

---

## Backup Strategy

### Postgres backup

```bash
# Daily backup of all databases
for db in userdb productdb orderdb paymentdb; do
  docker exec postgres-$db pg_dump -U ecom $db | gzip > /backups/${db}_$(date +%Y%m%d).sql.gz
done
```

Retention: 30 days. Rotate with:

```bash
find /backups -name "*.sql.gz" -mtime +30 -delete
```

### Redis backup

Redis is configured with RDB snapshots every 5 minutes (`save 300 1`). Snapshots are stored in the named volume `redis_data`. Mount this volume to a backup-aware path in production.
