-- 0022_batch_prediction_jobs.down.sql
BEGIN;

DROP TRIGGER IF EXISTS trg_batch_prediction_jobs_updated_at ON batch_prediction_jobs;
DROP TABLE IF EXISTS batch_prediction_jobs;

COMMIT;
