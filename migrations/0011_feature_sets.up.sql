-- 0011_feature_sets.up.sql
-- Feature set definitions (P-033). A feature set maps columns from a dataset
-- version into model-ready features with encoding/scaling and an optional
-- target. Definitions are mutable until versioned (P-034); the feature_sets
-- table holds the working definition per (dataset_version, name).
BEGIN;

CREATE TABLE feature_sets (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    dataset_version_id  uuid NOT NULL REFERENCES dataset_versions(id) ON DELETE CASCADE,
    name                text NOT NULL,
    description         text NOT NULL DEFAULT '',
    features            jsonb NOT NULL DEFAULT '[]'::jsonb,
    target_column       text NOT NULL DEFAULT '',
    problem_type        text NOT NULL DEFAULT ''
                        CHECK (problem_type IN ('', 'classification', 'regression')),
    status              text NOT NULL DEFAULT 'draft'
                        CHECK (status IN ('draft', 'active', 'deprecated')),
    version             integer NOT NULL DEFAULT 1,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    updated_by          uuid,
    deleted_at          timestamptz,
    UNIQUE (dataset_version_id, name)
);

CREATE INDEX idx_feature_sets_dataset_version
    ON feature_sets (dataset_version_id) WHERE deleted_at IS NULL;
CREATE TRIGGER trg_feature_sets_updated_at
    BEFORE UPDATE ON feature_sets
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

COMMIT;
