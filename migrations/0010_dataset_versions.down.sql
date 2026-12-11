-- 0010_dataset_versions.down.sql
BEGIN;
DROP TRIGGER IF EXISTS trg_dataset_versions_no_delete ON dataset_versions;
DROP TRIGGER IF EXISTS trg_dataset_versions_no_update ON dataset_versions;
DROP FUNCTION IF EXISTS aiforge_dataset_versions_immutable();
DROP TABLE IF EXISTS dataset_versions;
COMMIT;
