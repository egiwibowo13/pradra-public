-- 0038_password_reset_tokens.up.sql
-- Password reset tokens (P-017). A single-use, short-TTL token issued on
-- forgot-password and consumed by reset-password. Only the SHA-256 hash of
-- the raw token is stored (same principle as API tokens, P-013, and refresh
-- tokens, 0002) — the plaintext is emailed once and never persisted.
BEGIN;

CREATE TABLE password_reset_tokens (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash text NOT NULL UNIQUE,
    expires_at timestamptz NOT NULL,
    used_at    timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_password_reset_tokens_user ON password_reset_tokens (user_id);

COMMENT ON TABLE password_reset_tokens IS
    'Single-use password reset tokens (P-017): token_hash is SHA-256 of the raw token, raw value never persisted. used_at set on consumption; a used or expired token is rejected.';

COMMIT;
