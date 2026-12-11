-- 0012_feature_set_versions.up.sql
-- Immutable feature set versions (P-034). Materializes a feature set definition
-- into a model-ready output stored in object storage, with lineage to the
-- source dataset version and feature set. Versions are write-once.
BEGIN;

CREATE TABLE feature_set_versions (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    feature_set_id   uuid NOT NULL REFERENCES feature_sets(id) ON DELETE CASCADE,
    version_number   integer NOT NULL,
    dataset_version_id uuid NOT NULL REFERENCES dataset_versions(id) ON DELETE CASCADE,
    storage_key      text NOT NULL,
    row_count        bigint NOT NULL DEFAULT 0,
    size_bytes       bigint NOT NULL DEFAULT 0,
    config_snapshot jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_by       uuid REFERENCES users(id) ON DELETE SET NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    UNIQUE (feature_set_id, version_number)
);

CREATE INDEX idx_feature_set_versions_feature_set
    ON feature_set_versions (feature_set_id);
CREATE INDEX idx_feature_set_versions_dataset_version
    ON feature_set_versions (dataset_version_id);

-- Immutability: block UPDATE/DELETE on committed versions.
CREATE OR REPLACE FUNCTION aiforge_feature_set_versions_immutable()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
    RAISE EXCEPTION 'feature_set_versions are immutable';
END;
$$;

CREATE TRIGGER trg_feature_set_versions_no_update
    BEFORE UPDATE ON feature_set_versions
    FOR EACH ROW EXECUTE FUNCTION aiforge_feature_set_versions_immutable();
CREATE TRIGGER trg_feature_set_versions_no_delete
    BEFORE DELETE ON feature_set_versions
    FOR EACH ROW EXECUTE FUNCTION aiforge_feature_set_versions_immutable();

COMMIT;
