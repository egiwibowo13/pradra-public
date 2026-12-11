-- 0009_datasets.up.sql
-- Dataset family: a versioned, workspace-scoped collection of training data
-- (P-030 upload, P-031 validation/statistics, P-032 versioning). The family
-- record holds the staging storage key and validation/profile results; each
-- committed version is recorded in dataset_versions (P-032).
BEGIN;

CREATE TABLE datasets (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id    uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name            text NOT NULL,
    description     text NOT NULL DEFAULT '',
    source          text NOT NULL DEFAULT 'upload'
                    CHECK (source IN ('upload', 'connector', 'generated')),
    status          text NOT NULL DEFAULT 'uploaded'
                    CHECK (status IN ('uploaded', 'validating', 'validated', 'failed', 'deprecated')),
    storage_key     text NOT NULL DEFAULT '',
    format          text NOT NULL DEFAULT 'csv',
    size_bytes      bigint NOT NULL DEFAULT 0,
    row_count       bigint NOT NULL DEFAULT 0,
    schema_snapshot jsonb NOT NULL DEFAULT '[]'::jsonb,
    statistics      jsonb NOT NULL DEFAULT '{}'::jsonb,
    validation      jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_by      uuid REFERENCES users(id) ON DELETE SET NULL,
    version         integer NOT NULL DEFAULT 1,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    updated_by      uuid,
    deleted_at      timestamptz,
    UNIQUE (workspace_id, name)
);

CREATE INDEX idx_datasets_workspace
    ON datasets (workspace_id) WHERE deleted_at IS NULL;
CREATE INDEX idx_datasets_status
    ON datasets (status) WHERE deleted_at IS NULL;
CREATE TRIGGER trg_datasets_updated_at
    BEFORE UPDATE ON datasets
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

COMMIT;
