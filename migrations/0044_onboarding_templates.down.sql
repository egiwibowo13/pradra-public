BEGIN;

ALTER TABLE users        DROP COLUMN IF EXISTS onboarding_state;
ALTER TABLE datasets     DROP COLUMN IF EXISTS is_sample;
ALTER TABLE ai_solutions DROP COLUMN IF EXISTS is_sample;

COMMIT;
