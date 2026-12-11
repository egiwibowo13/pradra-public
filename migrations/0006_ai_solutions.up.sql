-- 0006_ai_solutions.up.sql
-- AI Solution: the business-problem container within a workspace (P-020).
BEGIN;

CREATE TABLE ai_solutions (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id    uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name            text NOT NULL,
    description     text NOT NULL DEFAULT '',
    business_domain text NOT NULL DEFAULT '',
    status          text NOT NULL DEFAULT 'draft'
                    CHECK (status IN ('draft', 'active', 'deprecated', 'archived')),
    metadata        jsonb NOT NULL DEFAULT '{}'::jsonb,
    owner_id        uuid REFERENCES users(id) ON DELETE SET NULL,
    version         integer NOT NULL DEFAULT 1,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    updated_by      uuid,
    deleted_at      timestamptz,
    UNIQUE (workspace_id, name)
);

CREATE INDEX idx_ai_solutions_workspace
    ON ai_solutions (workspace_id) WHERE deleted_at IS NULL;
CREATE INDEX idx_ai_solutions_status
    ON ai_solutions (status) WHERE deleted_at IS NULL;
CREATE TRIGGER trg_ai_solutions_updated_at
    BEFORE UPDATE ON ai_solutions
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

COMMIT;
