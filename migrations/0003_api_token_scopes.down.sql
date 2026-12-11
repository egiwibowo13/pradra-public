-- 0003_api_token_scopes.down.sql
BEGIN;
ALTER TABLE api_tokens DROP COLUMN IF EXISTS scopes;
COMMIT;
