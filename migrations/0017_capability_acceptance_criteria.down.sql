BEGIN;

ALTER TABLE ai_capabilities
    DROP COLUMN IF EXISTS acceptance_criteria;

COMMIT;
