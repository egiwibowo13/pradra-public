-- 0002_refresh_tokens.up.sql
-- Persisted refresh tokens for rotation + revocation (P-012).
--
-- Refresh tokens are JWTs whose jti maps to a row here. On rotation the old jti
-- is marked revoked and a new row in the same family is inserted. Presenting a
-- revoked/unknown jti is treated as token theft and revokes the whole family.
BEGIN;

CREATE TABLE refresh_tokens (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    jti        text NOT NULL UNIQUE,
    family_id  uuid NOT NULL,
    status     text NOT NULL DEFAULT 'active'
               CHECK (status IN ('active', 'revoked')),
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_refresh_tokens_user ON refresh_tokens (user_id);
CREATE INDEX idx_refresh_tokens_family ON refresh_tokens (family_id);

COMMIT;
