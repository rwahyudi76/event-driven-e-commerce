-- Order Service — initial schema

BEGIN;

CREATE EXTENSION IF NOT EXISTS "pgcrypto";

CREATE TYPE order_status AS ENUM (
    'pending',
    'stock_reserved',
    'payment_pending',
    'confirmed',
    'completed',
    'cancelled',
    'timed_out'
);

CREATE TABLE IF NOT EXISTS orders (
    id           UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      UUID         NOT NULL,
    status       order_status NOT NULL DEFAULT 'pending',
    total_amount NUMERIC(12,2) NOT NULL CHECK (total_amount >= 0),
    notes        TEXT,
    created_at   TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_orders_user_id    ON orders (user_id);
CREATE INDEX IF NOT EXISTS idx_orders_status     ON orders (status);
CREATE INDEX IF NOT EXISTS idx_orders_created_at ON orders (created_at DESC);

CREATE OR REPLACE FUNCTION update_updated_at_column()
RETURNS TRIGGER AS $$
BEGIN
    NEW.updated_at = NOW();
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_orders_updated_at ON orders;
CREATE TRIGGER trg_orders_updated_at
    BEFORE UPDATE ON orders
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TABLE IF NOT EXISTS order_items (
    id         UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id   UUID         NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
    product_id UUID         NOT NULL,
    quantity   INTEGER      NOT NULL CHECK (quantity > 0),
    price      NUMERIC(12,2) NOT NULL CHECK (price >= 0),
    created_at TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_order_items_order_id   ON order_items (order_id);
CREATE INDEX IF NOT EXISTS idx_order_items_product_id ON order_items (product_id);

-- Saga state tracks each step in the order placement choreography.
CREATE TYPE saga_step AS ENUM (
    'order_created',
    'stock_reserve_requested',
    'stock_reserved',
    'payment_requested',
    'payment_completed',
    'order_confirmed',
    'compensate_stock',
    'compensate_payment',
    'failed',
    'completed'
);

CREATE TYPE saga_status AS ENUM ('in_progress', 'completed', 'failed');

CREATE TABLE IF NOT EXISTS saga_state (
    id         UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id   UUID        NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
    step       saga_step   NOT NULL,
    status     saga_status NOT NULL DEFAULT 'in_progress',
    payload    JSONB,
    error_msg  TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_saga_state_order_id ON saga_state (order_id);
CREATE INDEX IF NOT EXISTS idx_saga_state_status          ON saga_state (status);

DROP TRIGGER IF EXISTS trg_saga_state_updated_at ON saga_state;
CREATE TRIGGER trg_saga_state_updated_at
    BEFORE UPDATE ON saga_state
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

COMMIT;
