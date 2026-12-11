-- Deployment service (P-060): a deployment is a running inference target that
-- serves one published model version for a capability in one environment. MVP
-- supports the production environment only; runtime config is stored per
-- deployment so it can be reprovisioned. One deployment per (capability_id,
-- environment) keeps the endpoint stable (docs/14-model-deployment.md).
BEGIN;

CREATE TABLE deployments (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id     uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    capability_id    uuid NOT NULL REFERENCES ai_capabilities(id) ON DELETE CASCADE,
    model_version_id uuid NOT NULL REFERENCES models(id) ON DELETE RESTRICT,
    environment      text NOT NULL DEFAULT 'production'
                     CHECK (environment IN ('dev', 'staging', 'production')),
    status           text NOT NULL DEFAULT 'created'
                     CHECK (status IN ('created', 'starting', 'running', 'stopped', 'failed')),
    endpoint         text NOT NULL DEFAULT '',
    runtime_config   jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_by       uuid REFERENCES users(id) ON DELETE SET NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    UNIQUE (capability_id, environment)
);

CREATE INDEX idx_deployments_workspace
    ON deployments (workspace_id, created_at DESC);
CREATE INDEX idx_deployments_capability
    ON deployments (capability_id);

CREATE TRIGGER trg_deployments_updated_at
    BEFORE UPDATE ON deployments
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

COMMIT;
