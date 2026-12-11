-- Plugin System (P-122). An org-scoped registry that lets an organization
-- extend the platform with its own algorithm / connector / metric / transform
-- code, packaged as an OCI image + manifest and run out-of-process in the
-- isolated plugin runtime (never inside the Go control plane).
--
-- Data model (docs/future/03-plugin-system.md):
--   plugins          — one logical extension, org-scoped, typed, certified flag
--   plugin_versions  — immutable, digest-pinned image + manifest per version
--   plugin_grants    — which workspaces of the owning org may use the plugin
--
-- Versioning (§6.1 / Everything Versioned): a plugin version is immutable once
-- enabled; a change is a new version. The image is DIGEST-pinned — a mutable
-- tag is refused at registration in Go (a tag defeats reproducibility). Tenant
-- scoping is org_id on plugins; grants add the workspace boundary. FKs use
-- ON DELETE RESTRICT per §6.1.
BEGIN;

CREATE TABLE plugins (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id      uuid NOT NULL REFERENCES organizations(id) ON DELETE RESTRICT,
    -- algorithm | connector | metric | transform (whitelisted in Go).
    type        text NOT NULL,
    name        text NOT NULL,
    description text NOT NULL DEFAULT '',
    -- submitted | validated | enabled | deprecated | disabled.
    status      text NOT NULL DEFAULT 'submitted',
    -- Certified plugins are shared globally after a manual platform security
    -- review — the only cross-tenant path, deliberately manual.
    certified   boolean NOT NULL DEFAULT false,

    created_by  uuid,
    updated_by  uuid,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    deleted_at  timestamptz
);

-- One live plugin per (org, type, name), case-insensitive.
CREATE UNIQUE INDEX idx_plugins_org_type_name
    ON plugins (org_id, type, lower(name))
    WHERE deleted_at IS NULL;

CREATE INDEX idx_plugins_org ON plugins (org_id) WHERE deleted_at IS NULL;
-- Certified lookups scan cross-tenant, so an index without the org filter.
CREATE INDEX idx_plugins_certified ON plugins (type) WHERE certified AND deleted_at IS NULL;

CREATE TABLE plugin_versions (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    plugin_id         uuid NOT NULL REFERENCES plugins(id) ON DELETE RESTRICT,
    -- Monotonic per plugin, assigned by the service.
    version           integer NOT NULL,
    -- Human image reference (repo:tag or repo@sha256:...), informational.
    image_ref         text NOT NULL,
    -- The pinned content digest (sha256:<64hex>) — the immutable identity.
    image_digest      text NOT NULL,
    -- Declared manifest: type, interface_version, entrypoint, resources, config.
    manifest          jsonb NOT NULL DEFAULT '{}',
    -- e.g. algorithm/v1 — supported N/N-1 per type, enforced in Go.
    interface_version text NOT NULL,
    -- submitted | validated | enabled | deprecated | disabled.
    status            text NOT NULL DEFAULT 'submitted',
    -- Non-empty once a smoke invocation has run (validation provenance).
    validated_at      timestamptz,

    created_by        uuid,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    deleted_at        timestamptz
);

CREATE UNIQUE INDEX idx_plugin_versions_plugin_version
    ON plugin_versions (plugin_id, version)
    WHERE deleted_at IS NULL;
-- A digest is pinned to exactly one version of a plugin (re-registering the
-- same image is a no-op, not a second version).
CREATE UNIQUE INDEX idx_plugin_versions_plugin_digest
    ON plugin_versions (plugin_id, image_digest)
    WHERE deleted_at IS NULL;
CREATE INDEX idx_plugin_versions_plugin ON plugin_versions (plugin_id) WHERE deleted_at IS NULL;

CREATE TABLE plugin_grants (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    plugin_id    uuid NOT NULL REFERENCES plugins(id) ON DELETE RESTRICT,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE RESTRICT,
    created_by   uuid,
    created_at   timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX idx_plugin_grants_plugin_workspace
    ON plugin_grants (plugin_id, workspace_id);
CREATE INDEX idx_plugin_grants_workspace ON plugin_grants (workspace_id);

-- Permissions. manage:plugin runs the org-scoped registry (org_admin + platform
-- admin). certify:plugin flips the cross-tenant certified flag — platform_admin
-- only, since a certified plugin becomes usable by every org.
INSERT INTO permissions (action, resource, description) VALUES
  ('manage', 'plugin',  'Manage the organization''s plugins (register, version, grant, enable)'),
  ('certify', 'plugin', 'Certify a plugin for global cross-tenant use (platform security review)')
ON CONFLICT (action, resource) DO NOTHING;

-- platform_admin gets both.
INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r CROSS JOIN permissions p
WHERE r.name = 'platform_admin' AND r.scope = 'platform'
  AND p.resource = 'plugin' AND p.action IN ('manage', 'certify')
ON CONFLICT (role_id, permission_id) DO NOTHING;

-- org_admin manages its own plugins but cannot certify (cross-tenant).
INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r
JOIN permissions p ON (p.action, p.resource) = ('manage', 'plugin')
WHERE r.name = 'org_admin' AND r.scope = 'organization'
ON CONFLICT (role_id, permission_id) DO NOTHING;

COMMIT;
