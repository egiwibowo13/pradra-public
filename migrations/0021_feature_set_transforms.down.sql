-- 0021_feature_set_transforms.down.sql
BEGIN;

ALTER TABLE feature_set_versions
    DROP COLUMN IF EXISTS transform_program,
    DROP COLUMN IF EXISTS reference_time;

COMMIT;
