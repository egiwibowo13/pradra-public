-- 0012_feature_set_versions.down.sql
BEGIN;
DROP TRIGGER IF EXISTS trg_feature_set_versions_no_delete ON feature_set_versions;
DROP TRIGGER IF EXISTS trg_feature_set_versions_no_update ON feature_set_versions;
DROP FUNCTION IF EXISTS aiforge_feature_set_versions_immutable();
DROP TABLE IF EXISTS feature_set_versions;
COMMIT;
