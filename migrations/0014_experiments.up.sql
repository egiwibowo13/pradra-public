-- 0014_experiments.up.sql
-- Experiment tracking (P-043). One experiment per training job; created when
-- the job starts and finalized with params, metrics, logs ref, and artifact
-- refs when it completes. Experiments are immutable once recorded (append-only
-- via service; UPDATE is allowed only to transition status/fields).
BEGIN;

CREATE TABLE experiments (
    id                    uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id          uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    job_id                uuid NOT NULL REFERENCES training_jobs(id) ON DELETE CASCADE,
    feature_set_version_id uuid NOT NULL REFERENCES feature_set_versions(id) ON DELETE CASCADE,
    algorithm             text NOT NULL,
    params                jsonb NOT NULL DEFAULT '{}'::jsonb,
    metrics               jsonb NOT NULL DEFAULT '{}'::jsonb,
    status                text NOT NULL DEFAULT 'running'
                          CHECK (status IN ('running', 'succeeded', 'failed', 'cancelled')),
    logs_ref              text NOT NULL DEFAULT '',
    artifact_ref          text NOT NULL DEFAULT '',
    error                 text NOT NULL DEFAULT '',
    created_by            uuid REFERENCES users(id) ON DELETE SET NULL,
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now(),
    ended_at              timestamptz,
    UNIQUE (job_id)
);

CREATE INDEX idx_experiments_workspace
    ON experiments (workspace_id);
CREATE INDEX idx_experiments_status
    ON experiments (status);
CREATE INDEX idx_experiments_algorithm
    ON experiments (algorithm);
CREATE TRIGGER trg_experiments_updated_at
    BEFORE UPDATE ON experiments
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

COMMIT;
