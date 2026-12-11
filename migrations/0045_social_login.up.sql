-- P-016 Social login (Sign in with Google).
-- user_identities: generic provider→platform-user link (Google only for now).
-- oauth_login_states: ephemeral, single-use CSRF/PKCE/nonce state (10 min TTL).

CREATE TABLE user_identities (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id          uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    provider         text NOT NULL CHECK (provider IN ('google')),
    provider_subject text NOT NULL,
    email            text NOT NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    deleted_at       timestamptz
);

-- Link key is (provider, provider_subject); a soft-deleted (unlinked) identity
-- must not block re-linking, hence the partial index.
CREATE UNIQUE INDEX user_identities_provider_subject_key
    ON user_identities (provider, provider_subject) WHERE deleted_at IS NULL;
CREATE INDEX user_identities_user_idx
    ON user_identities (user_id) WHERE deleted_at IS NULL;

-- Ephemeral single-use rows, not an entity: no uuid PK / soft-delete (§6.1
-- applies to entity tables). The random state string is the natural key.
CREATE TABLE oauth_login_states (
    state      text PRIMARY KEY,
    provider   text NOT NULL,
    nonce      text NOT NULL,
    verifier   text NOT NULL,
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
