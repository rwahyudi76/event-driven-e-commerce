-- Migration 002: CQRS read model table for the order service.
-- This denormalized table is populated and kept in sync by the projector
-- (services/order/internal/cqrs/projector.go).  It is NEVER written to by
-- the command-side write path; only the event projector touches it.

CREATE TABLE IF NOT EXISTS order_read_model (
    order_id      TEXT        NOT NULL,
    user_name     TEXT        NOT NULL DEFAULT '',
    user_email    TEXT        NOT NULL DEFAULT '',
    -- items_json stores a pre-serialised JSON array of
    -- { product_id, product_name, quantity, price } objects so the
    -- read path never needs a JOIN to reconstruct the line items.
    items_json    JSONB       NOT NULL DEFAULT '[]',
    total_amount  NUMERIC(12,2) NOT NULL DEFAULT 0,
    status        TEXT        NOT NULL DEFAULT 'PENDING',
    -- cancel_reason is NULL for non-cancelled orders.
    cancel_reason TEXT,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT pk_order_read_model PRIMARY KEY (order_id)
);

-- Support fast lookups by user email (used by ListByUser).
CREATE INDEX IF NOT EXISTS idx_order_read_model_user_email
    ON order_read_model (user_email);

-- Support fast filtered queries by status (e.g. all PENDING orders).
CREATE INDEX IF NOT EXISTS idx_order_read_model_status
    ON order_read_model (status);

-- Support time-series queries (newest orders first per user).
CREATE INDEX IF NOT EXISTS idx_order_read_model_created_at
    ON order_read_model (created_at DESC);

-- GIN index on items_json enables efficient JSON containment searches,
-- e.g. finding all orders that contain a specific product_id.
CREATE INDEX IF NOT EXISTS idx_order_read_model_items_gin
    ON order_read_model USING GIN (items_json);

COMMENT ON TABLE order_read_model IS
    'Denormalized CQRS read model. Written only by the event projector. '
    'Never written by the command path. See cqrs/projector.go.';
