-- 0022_batch_prediction_jobs.up.sql
-- Batch prediction jobs (P-081). A batch job scores many records asynchronously
-- against the deployment that was live when the job was submitted, and writes
-- the results to object storage (docs/15-prediction-service.md).
--
-- The deployment, artifact and input contract are snapshotted onto the row at
-- submit time rather than resolved at process time: a redeploy or a contract
-- edit mid-job must not split one result file across two model versions.
--
-- reference_time is likewise frozen at submit. Derived features (P-088) are
-- recomputed at serving time against a reference_time; for a real-time request
-- that is "now", but a batch job spanning hours would otherwise let
-- days_since(...) drift between its first and last row. Freezing it makes a
-- job's output a pure function of its input.
BEGIN;

CREATE TABLE batch_prediction_jobs (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id       uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    capability_id      uuid NOT NULL REFERENCES ai_capabilities(id) ON DELETE CASCADE,
    -- Snapshot of the serving deployment. Not a FK: the job's result file must
    -- outlive a deleted deployment, and the audit question "which deployment
    -- produced this file" still has an answer afterwards.
    deployment_id      uuid NOT NULL,
    artifact_ref       text NOT NULL,
    input_schema       jsonb NOT NULL DEFAULT '{}'::jsonb,
    output_schema      jsonb NOT NULL DEFAULT '{}'::jsonb,

    status             text NOT NULL DEFAULT 'queued'
                       CHECK (status IN ('queued', 'running', 'succeeded', 'failed', 'cancelled')),

    -- Object-storage key of the input. Inline `inputs` are staged to storage at
    -- submit as JSONL, so the worker only ever reads from one place.
    input_key          text NOT NULL,
    input_format       text NOT NULL CHECK (input_format IN ('jsonl', 'csv')),
    output_key         text NOT NULL DEFAULT '',

    reference_time     timestamptz NOT NULL,
    total_rows         integer NOT NULL DEFAULT 0,
    processed_rows     integer NOT NULL DEFAULT 0,
    failed_rows        integer NOT NULL DEFAULT 0,

    error              text NOT NULL DEFAULT '',
    created_by         uuid REFERENCES users(id) ON DELETE SET NULL,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    started_at         timestamptz,
    finished_at        timestamptz
);

CREATE INDEX idx_batch_prediction_jobs_workspace
    ON batch_prediction_jobs (workspace_id, created_at DESC);
CREATE INDEX idx_batch_prediction_jobs_capability
    ON batch_prediction_jobs (capability_id);
CREATE INDEX idx_batch_prediction_jobs_status
    ON batch_prediction_jobs (status);

CREATE TRIGGER trg_batch_prediction_jobs_updated_at
    BEFORE UPDATE ON batch_prediction_jobs
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

COMMIT;
