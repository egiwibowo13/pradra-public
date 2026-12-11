-- Model registry promotions (P-052): one audit row per registry action
-- (publish, activate, rollback, archive) so promotion history is queryable
-- per model and per capability. Rollback walks this history to find the
-- prior active version.
BEGIN;

CREATE TABLE model_promotions (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    model_id      uuid NOT NULL REFERENCES models(id) ON DELETE CASCADE,
    workspace_id  uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    action        text NOT NULL
                  CHECK (action IN ('publish', 'activate', 'rollback', 'archive')),
    from_stage    text NOT NULL DEFAULT '',
    to_stage      text NOT NULL DEFAULT '',
    capability_id uuid REFERENCES ai_capabilities(id) ON DELETE SET NULL,
    detail        jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_by    uuid REFERENCES users(id) ON DELETE SET NULL,
    created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_model_promotions_model
    ON model_promotions (model_id, created_at DESC);
CREATE INDEX idx_model_promotions_capability
    ON model_promotions (capability_id, created_at DESC);

COMMIT;
