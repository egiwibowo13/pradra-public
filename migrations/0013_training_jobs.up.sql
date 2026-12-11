-- 0013_training_jobs.up.sql
-- Training jobs (P-040). A job represents one asynchronous training run that is
-- dispatched to the Python training runtime via the queue. Status transitions
-- are enforced in the service layer; the DB only stores the canonical state.
BEGIN;

CREATE TABLE training_jobs (
    id                    uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id          uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    feature_set_version_id uuid NOT NULL REFERENCES feature_set_versions(id) ON DELETE CASCADE,
    algorithm             text NOT NULL,
    hyperparams           jsonb NOT NULL DEFAULT '{}'::jsonb,
    status                text NOT NULL DEFAULT 'queued'
                          CHECK (status IN ('queued', 'running', 'succeeded', 'failed', 'cancelled')),
    result                jsonb NOT NULL DEFAULT '{}'::jsonb,
    error                 text NOT NULL DEFAULT '',
    attempt               integer NOT NULL DEFAULT 0,
    max_attempts          integer NOT NULL DEFAULT 1,
    created_by            uuid REFERENCES users(id) ON DELETE SET NULL,
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now(),
    started_at            timestamptz,
    finished_at           timestamptz
);

CREATE INDEX idx_training_jobs_workspace
    ON training_jobs (workspace_id);
CREATE INDEX idx_training_jobs_status
    ON training_jobs (status);
CREATE TRIGGER trg_training_jobs_updated_at
    BEFORE UPDATE ON training_jobs
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

COMMIT;
