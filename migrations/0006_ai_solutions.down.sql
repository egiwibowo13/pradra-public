-- 0006_ai_solutions.down.sql
BEGIN;
DROP TRIGGER IF EXISTS trg_ai_solutions_updated_at ON ai_solutions;
DROP TABLE IF EXISTS ai_solutions;
COMMIT;
