-- 0003_api_token_scopes.up.sql
-- Add scopes to api_tokens (P-013). Scopes are coarse-grained ("read", "write")
-- stored as a text array; fine-grained scopes are post-MVP.
BEGIN;

ALTER TABLE api_tokens
    ADD COLUMN scopes text[] NOT NULL DEFAULT '{}'::text[];

COMMIT;
