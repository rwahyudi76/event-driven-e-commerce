-- Webhook System — initial schema
-- Creates the webhooks registration table and the webhook_deliveries audit log.

BEGIN;

-- ---------------------------------------------------------------------------
-- webhooks: one row per registered webhook endpoint
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS webhooks (
    id         TEXT        NOT NULL,
    tenant_id  TEXT        NOT NULL,
    url        TEXT        NOT NULL,
    -- Comma-separated event type strings the webhook subscribes to.
    -- e.g. 'order.confirmed,payment.completed'
    events     TEXT        NOT NULL,
    -- HMAC-SHA256 signing secret; never returned via API responses.
    secret     TEXT        NOT NULL,
    is_active  BOOLEAN     NOT NULL DEFAULT true,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT pk_webhooks PRIMARY KEY (id)
);

-- Quickly list all active webhooks for a tenant.
CREATE INDEX IF NOT EXISTS idx_webhooks_tenant_active
    ON webhooks (tenant_id, is_active);

-- Full-text-style substring scan on the events column for FindActive.
-- In production, normalise events to TEXT[] and use the GIN index below
-- instead of the LIKE search pattern used in registry.go.
--
-- Example future migration:
--   ALTER TABLE webhooks ADD COLUMN event_types TEXT[];
--   CREATE INDEX idx_webhooks_event_types ON webhooks USING GIN(event_types);
CREATE INDEX IF NOT EXISTS idx_webhooks_events
    ON webhooks (events);

-- ---------------------------------------------------------------------------
-- webhook_deliveries: one row per delivery attempt (success or failure)
-- ---------------------------------------------------------------------------
CREATE TYPE webhook_delivery_status AS ENUM ('success', 'failed', 'retry');

CREATE TABLE IF NOT EXISTS webhook_deliveries (
    id            TEXT                     NOT NULL,
    webhook_id    TEXT                     NOT NULL REFERENCES webhooks(id) ON DELETE CASCADE,
    event_type    TEXT                     NOT NULL,
    -- HTTP response status code (0 if the request never reached the target).
    status_code   INTEGER                  NOT NULL DEFAULT 0,
    status        webhook_delivery_status  NOT NULL,
    error_message TEXT                     NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ              NOT NULL DEFAULT NOW(),

    CONSTRAINT pk_webhook_deliveries PRIMARY KEY (id)
);

-- Paginate delivery history by webhook_id, newest first.
CREATE INDEX IF NOT EXISTS idx_webhook_deliveries_webhook_id
    ON webhook_deliveries (webhook_id, created_at DESC);

-- Monitor delivery status across all webhooks (dashboard queries).
CREATE INDEX IF NOT EXISTS idx_webhook_deliveries_status
    ON webhook_deliveries (status, created_at DESC);

-- Allow efficient lookup of failed/retry deliveries for a retry sweep job.
CREATE INDEX IF NOT EXISTS idx_webhook_deliveries_failed
    ON webhook_deliveries (status, webhook_id)
    WHERE status IN ('failed', 'retry');

COMMIT;
