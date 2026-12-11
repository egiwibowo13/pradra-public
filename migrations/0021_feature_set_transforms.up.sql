-- 0021_feature_set_transforms.up.sql
-- Feature transform expressions / derived features (P-088).
--
-- The `transform` expression itself lives inside the existing
-- feature_sets.features jsonb array, so no column is added there: entries
-- written before this migration simply have no `transform` key and keep
-- behaving as direct column mappings.
--
-- Each materialized version additionally stores the compiled transform program
-- (the whitelist AST, ready to ship to the Python runtime) and the
-- reference_time that was frozen into the materialized CSV, so the
-- materialization is reproducible and the training-time semantics of a derived
-- feature are auditable.
BEGIN;

ALTER TABLE feature_set_versions
    ADD COLUMN transform_program jsonb NOT NULL DEFAULT '{}'::jsonb,
    ADD COLUMN reference_time    timestamptz;

COMMENT ON COLUMN feature_set_versions.transform_program IS
    'Compiled derived-feature expressions (P-088). Empty object when the feature set has no transforms.';
COMMENT ON COLUMN feature_set_versions.reference_time IS
    'Instant `reference_time` resolved to when this version was materialized. Serving substitutes the request time.';

COMMIT;
