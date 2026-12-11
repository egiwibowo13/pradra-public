-- 0007_ai_capabilities.down.sql
BEGIN;
DROP TRIGGER IF EXISTS trg_ai_capabilities_updated_at ON ai_capabilities;
DROP TABLE IF EXISTS ai_capabilities;
COMMIT;
