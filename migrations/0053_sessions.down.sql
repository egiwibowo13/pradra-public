-- Reverse P-204. agent_runs.session_id must go before sessions is dropped, or
-- the FK blocks the DROP TABLE.
BEGIN;

DROP INDEX IF EXISTS idx_agent_runs_session;
ALTER TABLE agent_runs DROP COLUMN IF EXISTS session_id;

DROP TABLE IF EXISTS session_messages;
DROP TABLE IF EXISTS sessions;

COMMIT;
