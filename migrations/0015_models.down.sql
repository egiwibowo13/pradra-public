BEGIN;
DROP TRIGGER IF EXISTS trg_models_updated_at ON models;
DROP TABLE IF EXISTS models;
COMMIT;
