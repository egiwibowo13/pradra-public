BEGIN;

DROP INDEX IF EXISTS idx_ai_solutions_default_generative;
ALTER TABLE ai_solutions DROP COLUMN IF EXISTS is_default_generative;

COMMIT;
