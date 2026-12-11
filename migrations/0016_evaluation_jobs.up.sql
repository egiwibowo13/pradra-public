-- Evaluation pipeline (P-050). One row per evaluation run of a candidate
-- model: configurable split, computed metrics report (JSON), and job status.
-- The report is persisted for the acceptance gate (P-051) and audit.
BEGIN;

CREATE TABLE evaluation_jobs (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    model_id     uuid NOT NULL REFERENCES models(id) ON DELETE CASCADE,
    status       text NOT NULL DEFAULT 'queued'
                 CHECK (status IN ('queued', 'running', 'succeeded', 'failed')),
    split        jsonb NOT NULL DEFAULT '{}'::jsonb,
    report       jsonb NOT NULL DEFAULT '{}'::jsonb,
    error        text NOT NULL DEFAULT '',
    created_by   uuid REFERENCES users(id) ON DELETE SET NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    started_at   timestamptz,
    finished_at  timestamptz
);

CREATE INDEX idx_evaluation_jobs_workspace
    ON evaluation_jobs (workspace_id);
CREATE INDEX idx_evaluation_jobs_model
    ON evaluation_jobs (model_id, created_at DESC);
CREATE TRIGGER trg_evaluation_jobs_updated_at
    BEFORE UPDATE ON evaluation_jobs
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

COMMIT;
