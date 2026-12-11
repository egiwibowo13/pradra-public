-- 0046_email_verification.up.sql
-- Email verification on register (P-019). A new registration is created
-- unverified and cannot log in until the emailed link is consumed. Verification
-- is tracked by users.email_verified_at (NULL = unverified), kept separate from
-- the account lifecycle `status` (a verified user can still be suspended).
--
-- The token table mirrors password_reset_tokens (0038): only the SHA-256 hash of
-- the raw token is stored, the plaintext is emailed once and never persisted,
-- and a token is single-use (used_at) with a short TTL (expires_at).
BEGIN;

ALTER TABLE users ADD COLUMN email_verified_at timestamptz;

-- Backfill: every existing account has already logged in, so it must not be
-- locked out by this gate. Only NEW registrations require verification.
UPDATE users SET email_verified_at = created_at WHERE email_verified_at IS NULL;

CREATE TABLE email_verification_tokens (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash text NOT NULL UNIQUE,
    expires_at timestamptz NOT NULL,
    used_at    timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_email_verification_tokens_user ON email_verification_tokens (user_id);

COMMENT ON COLUMN users.email_verified_at IS
    'When the user verified their email (P-019). NULL = unverified; login is blocked (EMAIL_UNVERIFIED) until set. Independent of status.';
COMMENT ON TABLE email_verification_tokens IS
    'Single-use email verification tokens (P-019): token_hash is SHA-256 of the raw token, raw value never persisted. used_at set on consumption; a used or expired token is rejected.';

COMMIT;
