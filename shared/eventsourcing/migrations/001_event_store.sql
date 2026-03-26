-- Event Sourcing — initial schema
-- Creates the append-only event_store table and the aggregate_snapshots
-- table. Both tables are used by the shared/eventsourcing package.

BEGIN;

-- ---------------------------------------------------------------------------
-- event_store: append-only ledger of all domain events
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS event_store (
    id           TEXT        NOT NULL,
    aggregate_id TEXT        NOT NULL,
    event_type   TEXT        NOT NULL,
    payload      BYTEA       NOT NULL,
    version      INTEGER     NOT NULL CHECK (version >= 1),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT pk_event_store PRIMARY KEY (id),
    -- Enforce that each (aggregate, version) pair is written exactly once.
    -- This is the optimistic-concurrency guard: a concurrent writer at the
    -- same version will hit a unique violation.
    CONSTRAINT uq_event_store_agg_version UNIQUE (aggregate_id, version)
);

-- Fast lookup of all events for a given aggregate, ordered by version.
CREATE INDEX IF NOT EXISTS idx_event_store_aggregate_id
    ON event_store (aggregate_id, version ASC);

-- Useful for querying recent events across all aggregates (monitoring, replay).
CREATE INDEX IF NOT EXISTS idx_event_store_created_at
    ON event_store (created_at DESC);

-- Partial index for quick lookup of the latest version per aggregate.
-- Used by AppendEvent's version-conflict check.
CREATE INDEX IF NOT EXISTS idx_event_store_agg_max_version
    ON event_store (aggregate_id, version DESC);

-- Event type index for filtering by domain event kind (e.g. "order.created").
CREATE INDEX IF NOT EXISTS idx_event_store_event_type
    ON event_store (event_type);

-- ---------------------------------------------------------------------------
-- aggregate_snapshots: one row per aggregate, updated on each snapshot save
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS aggregate_snapshots (
    id           TEXT        NOT NULL,
    aggregate_id TEXT        NOT NULL,
    version      INTEGER     NOT NULL CHECK (version >= 1),
    state        BYTEA       NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT pk_aggregate_snapshots PRIMARY KEY (id),
    -- Only one snapshot per aggregate is kept at a time.
    -- SaveSnapshot uses ON CONFLICT (aggregate_id) DO UPDATE to replace it.
    CONSTRAINT uq_aggregate_snapshots_agg UNIQUE (aggregate_id)
);

-- Index for direct lookup by aggregate_id (the common read path).
CREATE INDEX IF NOT EXISTS idx_aggregate_snapshots_aggregate_id
    ON aggregate_snapshots (aggregate_id);

COMMIT;
