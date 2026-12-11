-- Central secret management (P-148). Two stores exist today —
-- model_adapters.secret_ciphertext (P-140) and connectors.secret_ciphertext
-- (P-085) — each sealed with its own key, each write-only and unreusable
-- across resources. This adds a third, reusable store: a named, typed secret
-- sealed once under a single new key (AIFORGE_SECRET_KEY), referenced by id
-- from any consumer.
--
-- Additive / backward-compatible by design (locked decision, 2026-07-12): the
-- existing inline secret_ciphertext columns and their keys are untouched and
-- keep working. A model adapter or connector now ALSO carries a nullable
-- secret_id; when set it is the primary credential source, resolved from this
-- table at call time instead of the row's own ciphertext.
--
-- Secrets are org-scoped (sibling of model_adapters, not connectors): one
-- place to manage a credential that may back several adapters/connectors
-- across an org's workspaces. ON DELETE RESTRICT on the referencing FKs means
-- Postgres itself blocks a hard delete of a still-referenced secret; the
-- service layer additionally refuses a soft-delete while any registered
-- consumer still points at it (a friendlier 422 with a "how many" ahead of the
-- FK, which would only ever fire on a hard delete this schema never issues).
BEGIN;

CREATE TABLE secrets (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id              uuid NOT NULL REFERENCES organizations(id) ON DELETE RESTRICT,

    name                text NOT NULL,
    -- Type fixes the payload's field vocabulary (llm_api_key: api_key;
    -- db_credential: username/password; s3_credential: access_key/secret_key;
    -- opaque: value) — consumers pass it as the expected type when resolving,
    -- so a db_credential can never be fed to an llm_api_key consumer by id
    -- alone.
    type                text NOT NULL
                        CHECK (type IN ('llm_api_key', 'db_credential', 's3_credential', 'opaque')),

    -- AES-256-GCM sealed payload (internal/pkg/secret), keyed by
    -- AIFORGE_SECRET_KEY. Plaintext never persisted, returned, or
    -- audit-logged. The only read path to this column is the store's own
    -- Resolve; every other query selects everything else.
    value_ciphertext    bytea NOT NULL,
    -- Non-secret hint surfaced to a picker UI so a user can tell secrets
    -- apart without decrypting anything: e.g. {"last4": "abcd"} or
    -- {"username": "svc_ingest"}.
    hint                jsonb NOT NULL DEFAULT '{}',
    rotated_at          timestamptz,

    created_by          uuid,
    updated_by          uuid,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    deleted_at          timestamptz
);

-- One live name per org (case-insensitive) — the picker lists by name, so two
-- secrets named identically would be indistinguishable in the UI.
CREATE UNIQUE INDEX idx_secrets_org_name
    ON secrets (org_id, lower(name))
    WHERE deleted_at IS NULL;

CREATE INDEX idx_secrets_org
    ON secrets (org_id)
    WHERE deleted_at IS NULL;

CREATE TRIGGER trg_secrets_updated_at
    BEFORE UPDATE ON secrets
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

COMMENT ON TABLE secrets IS
    'Central named secret store (P-148): typed, org-scoped, sealed once, referenced by id from model_adapters/connectors. Additive alongside each resource''s own inline secret_ciphertext.';
COMMENT ON COLUMN secrets.value_ciphertext IS
    'AES-256-GCM sealed payload (AIFORGE_SECRET_KEY). Plaintext never persisted, returned, or audit-logged.';
COMMENT ON COLUMN secrets.hint IS
    'Non-secret metadata for display (e.g. last4, username). Never contains full secret material.';

-- ---------------------------------------------------------------------------
-- secret_id: additive nullable references from the two existing consumers.
-- Nullable + RESTRICT: a resource with no secret_id keeps using its own
-- inline secret_ciphertext exactly as before; once set, RESTRICT means the
-- referenced secret cannot be hard-deleted out from under it (belt to the
-- service-layer reference-count guard, which fires first with a clearer
-- error since this schema only ever soft-deletes).
-- ---------------------------------------------------------------------------
ALTER TABLE model_adapters
    ADD COLUMN secret_id uuid REFERENCES secrets(id) ON DELETE RESTRICT;

ALTER TABLE connectors
    ADD COLUMN secret_id uuid REFERENCES secrets(id) ON DELETE RESTRICT;

COMMENT ON COLUMN model_adapters.secret_id IS
    'Optional reference to a central secret (P-148, type llm_api_key). When set, this is the primary credential source at resolve time; secret_ciphertext stays as the additive fallback.';
COMMENT ON COLUMN connectors.secret_id IS
    'Optional reference to a central secret (P-148, type db_credential or s3_credential). When set, this is the primary credential source at sync time; secret_ciphertext stays as the additive fallback.';

-- ---------------------------------------------------------------------------
-- Permission: manage:secrets. Same grant shape as manage:model_adapter (0028)
-- / manage:finetune (0034).
-- ---------------------------------------------------------------------------
INSERT INTO permissions (action, resource, description) VALUES
  ('manage', 'secrets', 'Manage the organization''s central secret store')
ON CONFLICT (action, resource) DO NOTHING;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r CROSS JOIN permissions p
WHERE r.name = 'platform_admin' AND r.scope = 'platform'
  AND (p.action, p.resource) = ('manage', 'secrets')
ON CONFLICT (role_id, permission_id) DO NOTHING;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r
JOIN permissions p ON (p.action, p.resource) = ('manage', 'secrets')
WHERE r.name = 'org_admin' AND r.scope = 'organization'
ON CONFLICT (role_id, permission_id) DO NOTHING;

COMMIT;
