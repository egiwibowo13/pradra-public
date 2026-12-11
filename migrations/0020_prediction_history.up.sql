-- Prediction history (P-063): one row per served prediction, written
-- asynchronously off the request path. High-volume append-mostly event table
-- governed by a retention job (not by deployment lifecycle), so it carries
-- deployment_id/capability_id/user_id as plain indexed columns without foreign
-- keys — history survives deployment deletion and is only pruned by retention.
--
-- TimescaleDB is not part of the MVP stack, so this is a plain table with a
-- (deployment_id, created_at DESC) index for time-range queries and a
-- created_at index for the retention sweep. It can be promoted to a hypertable
-- or range-partitioned later without changing the application contract.
BEGIN;

CREATE TABLE prediction_history (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    deployment_id uuid NOT NULL,
    capability_id uuid NOT NULL,
    user_id       uuid,
    inputs        jsonb NOT NULL DEFAULT '{}'::jsonb,
    outputs       jsonb NOT NULL DEFAULT '{}'::jsonb,
    status        text NOT NULL DEFAULT 'succeeded'
                  CHECK (status IN ('succeeded', 'failed')),
    error         text NOT NULL DEFAULT '',
    latency_ms    integer NOT NULL DEFAULT 0,
    created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_prediction_history_deployment
    ON prediction_history (deployment_id, created_at DESC);
CREATE INDEX idx_prediction_history_created
    ON prediction_history (created_at);

COMMIT;
