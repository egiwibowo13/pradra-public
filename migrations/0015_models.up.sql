-- Model registry candidate registration (P-044). A model version is
-- registered from a succeeded experiment, versioned per (workspace_id, name).
-- Stage transitions beyond "candidate" (staging/production/archived) are
-- P-052 scope; the check constraint already allows those values so no later
-- migration is needed to widen it.
BEGIN;

CREATE TABLE models (
    id                     uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id           uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name                   text NOT NULL,
    version                integer NOT NULL,
    stage                  text NOT NULL DEFAULT 'candidate'
                           CHECK (stage IN ('candidate', 'staging', 'production', 'archived')),
    experiment_id          uuid NOT NULL REFERENCES experiments(id) ON DELETE CASCADE,
    feature_set_version_id uuid NOT NULL REFERENCES feature_set_versions(id) ON DELETE CASCADE,
    algorithm              text NOT NULL,
    artifact_ref           text NOT NULL,
    created_by             uuid REFERENCES users(id) ON DELETE SET NULL,
    created_at             timestamptz NOT NULL DEFAULT now(),
    updated_at             timestamptz NOT NULL DEFAULT now(),
    UNIQUE (workspace_id, name, version)
);

CREATE INDEX idx_models_workspace
    ON models (workspace_id);
CREATE INDEX idx_models_experiment
    ON models (experiment_id);
CREATE INDEX idx_models_workspace_name
    ON models (workspace_id, name);
CREATE TRIGGER trg_models_updated_at
    BEFORE UPDATE ON models
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

COMMIT;
