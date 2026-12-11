-- 0014_experiments.down.sql
BEGIN;
DROP TRIGGER IF EXISTS trg_experiments_updated_at ON experiments;
DROP TABLE IF EXISTS experiments;
COMMIT;
