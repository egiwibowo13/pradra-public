-- 0013_training_jobs.down.sql
BEGIN;
DROP TRIGGER IF EXISTS trg_training_jobs_updated_at ON training_jobs;
DROP TABLE IF EXISTS training_jobs;
COMMIT;
