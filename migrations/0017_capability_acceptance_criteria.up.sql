-- Acceptance criteria per capability (P-051): simple rules JSON
-- ({"rules":[{"metric","operator","threshold"}]}) checked against the latest
-- succeeded evaluation report before publish (P-052).
BEGIN;

ALTER TABLE ai_capabilities
    ADD COLUMN acceptance_criteria jsonb NOT NULL DEFAULT '{}'::jsonb;

COMMIT;
