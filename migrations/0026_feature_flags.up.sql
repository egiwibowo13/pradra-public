-- Organization Feature Flags (P-120). The shared "ship behind a flag, enable
-- per org once proven" substrate every future enhancement (P-121..P-185) gates
-- behind, so no enhancement rolls its own gating.
--
-- feature_flags     — the platform-global catalog: every flag the code knows
--                     about, its type, and its default. Default is OFF: a flag
--                     absent from an org's overrides resolves to this default,
--                     and the default for a boolean flag is false.
-- org_feature_flags — per-org overrides. A row exists only when an org has been
--                     explicitly set away from the default; unsetting deletes the
--                     row (revert to default), it is not a soft delete.
BEGIN;

CREATE TABLE feature_flags (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    -- Stable identifier used by code (flags.Enabled(ctx, org, "workflow_engine")).
    -- Immutable: renaming a key is a new flag, not an update. A real UNIQUE
    -- constraint (not a partial index) so org_feature_flags.flag_key can FK it.
    key           text NOT NULL UNIQUE,
    type          text NOT NULL CHECK (type IN ('boolean', 'config')),
    -- Boolean flags store true/false; config flags store an arbitrary JSON value.
    -- Off by default: a boolean seed is 'false', a config seed is whatever the
    -- feature treats as inactive.
    default_value jsonb NOT NULL DEFAULT 'false'::jsonb,
    description   text NOT NULL DEFAULT '',

    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
    -- No soft delete: the catalog is platform-global code-defined config, not
    -- tenant data, and an FK needs a live UNIQUE key. Deleting a flag hard-
    -- deletes it and cascades its overrides.
);

CREATE TRIGGER trg_feature_flags_updated_at
    BEFORE UPDATE ON feature_flags
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

CREATE TABLE org_feature_flags (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id      uuid NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    -- References the catalog by key. ON DELETE CASCADE so deleting a flag purges
    -- its overrides.
    flag_key    text NOT NULL REFERENCES feature_flags(key) ON DELETE CASCADE,
    value       jsonb NOT NULL,

    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    created_by  uuid,
    updated_by  uuid
);

-- One override row per (org, flag): a set is an upsert, an unset a delete.
CREATE UNIQUE INDEX idx_org_feature_flags_org_key
    ON org_feature_flags (org_id, flag_key);

CREATE TRIGGER trg_org_feature_flags_updated_at
    BEFORE UPDATE ON org_feature_flags
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

-- ---------------------------------------------------------------------------
-- Permission: manage:feature_flag. Granted to platform_admin (all scopes) and
-- org_admin (their org). Follows the 0004 seed style: idempotent inserts.
-- ---------------------------------------------------------------------------
INSERT INTO permissions (action, resource, description) VALUES
  ('manage', 'feature_flag', 'Manage organization feature flag overrides')
ON CONFLICT (action, resource) DO NOTHING;

-- platform_admin gets every permission, including this new one.
INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r CROSS JOIN permissions p
WHERE r.name = 'platform_admin' AND r.scope = 'platform'
  AND (p.action, p.resource) = ('manage', 'feature_flag')
ON CONFLICT (role_id, permission_id) DO NOTHING;

-- org_admin manages overrides within its own organization.
INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r
JOIN permissions p ON (p.action, p.resource) = ('manage', 'feature_flag')
WHERE r.name = 'org_admin' AND r.scope = 'organization'
ON CONFLICT (role_id, permission_id) DO NOTHING;

COMMENT ON TABLE feature_flags IS
    'Platform-global catalog of feature flags (P-120). Default is OFF; org overrides live in org_feature_flags.';

COMMIT;
