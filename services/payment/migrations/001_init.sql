-- Payment Service — initial schema

BEGIN;

CREATE EXTENSION IF NOT EXISTS "pgcrypto";

CREATE TYPE payment_status AS ENUM (
    'pending',
    'processing',
    'completed',
    'failed',
    'refunded'
);

CREATE TABLE IF NOT EXISTS payments (
    id             UUID           PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id       UUID           NOT NULL UNIQUE,
    amount         NUMERIC(12,2)  NOT NULL CHECK (amount > 0),
    status         payment_status NOT NULL DEFAULT 'pending',
    transaction_id TEXT           UNIQUE,
    payment_method TEXT           NOT NULL DEFAULT 'card'
                                  CHECK (payment_method IN ('card', 'bank_transfer', 'wallet', 'cod')),
    gateway_ref    TEXT,                        -- external PSP reference
    failure_reason TEXT,
    created_at     TIMESTAMPTZ    NOT NULL DEFAULT NOW(),
    updated_at     TIMESTAMPTZ    NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_payments_order_id       ON payments (order_id);
CREATE INDEX IF NOT EXISTS idx_payments_status         ON payments (status);
CREATE INDEX IF NOT EXISTS idx_payments_transaction_id ON payments (transaction_id);
CREATE INDEX IF NOT EXISTS idx_payments_created_at     ON payments (created_at DESC);

CREATE OR REPLACE FUNCTION update_updated_at_column()
RETURNS TRIGGER AS $$
BEGIN
    NEW.updated_at = NOW();
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_payments_updated_at ON payments;
CREATE TRIGGER trg_payments_updated_at
    BEFORE UPDATE ON payments
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

-- Audit log for every payment state transition.
CREATE TABLE IF NOT EXISTS payment_events (
    id         UUID           PRIMARY KEY DEFAULT gen_random_uuid(),
    payment_id UUID           NOT NULL REFERENCES payments(id) ON DELETE CASCADE,
    from_status payment_status,
    to_status   payment_status NOT NULL,
    note       TEXT,
    created_at TIMESTAMPTZ    NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_payment_events_payment_id ON payment_events (payment_id);

COMMIT;
