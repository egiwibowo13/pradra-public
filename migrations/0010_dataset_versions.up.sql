-- 0010_dataset_versions.up.sql
-- Immutable dataset versions (P-032). Each version freezes a snapshot of a
-- dataset family: the staged source object is copied to a versioned storage
-- key, and the schema/row_count at freeze time are recorded. Versions are
-- write-once — no UPDATE path is provided by the repository.
BEGIN;

CREATE TABLE dataset_versions (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    dataset_id      uuid NOT NULL REFERENCES datasets(id) ON DELETE CASCADE,
    version_number  integer NOT NULL,
    storage_key     text NOT NULL,
    schema_snapshot jsonb NOT NULL DEFAULT '[]'::jsonb,
    row_count       bigint NOT NULL DEFAULT 0,
    size_bytes      bigint NOT NULL DEFAULT 0,
    created_by      uuid REFERENCES users(id) ON DELETE SET NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (dataset_id, version_number)
);

CREATE INDEX idx_dataset_versions_dataset
    ON dataset_versions (dataset_id);

-- Immutability: block any UPDATE or DELETE on committed versions.
CREATE OR REPLACE FUNCTION aiforge_dataset_versions_immutable()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
    RAISE EXCEPTION 'dataset_versions are immutable';
END;
$$;

CREATE TRIGGER trg_dataset_versions_no_update
    BEFORE UPDATE ON dataset_versions
    FOR EACH ROW EXECUTE FUNCTION aiforge_dataset_versions_immutable();
CREATE TRIGGER trg_dataset_versions_no_delete
    BEFORE DELETE ON dataset_versions
    FOR EACH ROW EXECUTE FUNCTION aiforge_dataset_versions_immutable();

COMMIT;
