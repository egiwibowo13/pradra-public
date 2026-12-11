-- 0004_rbac_seed.up.sql
-- Seed predefined permissions, roles, and role_permissions (P-014).
-- Idempotent: uses ON CONFLICT DO NOTHING so re-running is safe.
BEGIN;

-- ---------------------------------------------------------------------------
-- Permissions (action:resource)
-- ---------------------------------------------------------------------------
INSERT INTO permissions (action, resource, description) VALUES
  ('create',  'organization', 'Create organizations'),
  ('read',    'organization', 'Read organizations'),
  ('update',  'organization', 'Update organizations'),
  ('delete',  'organization', 'Delete organizations'),
  ('manage',  'organization', 'Manage organization lifecycle (activate/suspend)'),
  ('create',  'workspace',    'Create workspaces'),
  ('read',    'workspace',    'Read workspaces'),
  ('update',  'workspace',    'Update workspaces'),
  ('delete',  'workspace',    'Delete workspaces'),
  ('manage',  'workspace',    'Manage workspace lifecycle (archive/restore)'),
  ('manage_members', 'workspace', 'Manage workspace members'),
  ('read',    'user',         'Read users'),
  ('manage',  'user',         'Manage users and role assignments'),
  ('admin',   'platform',     'Platform-wide administration')
ON CONFLICT (action, resource) DO NOTHING;

-- ---------------------------------------------------------------------------
-- Predefined roles (organization_id NULL for platform/org-template roles).
-- ---------------------------------------------------------------------------
INSERT INTO roles (name, scope, is_custom, description) VALUES
  ('platform_admin',   'platform',     false, 'Platform-wide administrator'),
  ('org_admin',        'organization', false, 'Organization administrator'),
  ('workspace_member', 'workspace',    false, 'Workspace member'),
  ('viewer',           'workspace',    false, 'Read-only viewer')
ON CONFLICT (scope, organization_id, name) DO NOTHING;

-- ---------------------------------------------------------------------------
-- role_permissions
-- ---------------------------------------------------------------------------

-- platform_admin: every permission.
INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r CROSS JOIN permissions p
WHERE r.name = 'platform_admin' AND r.scope = 'platform'
ON CONFLICT (role_id, permission_id) DO NOTHING;

-- org_admin: workspace CRUD + manage + manage_members; organization read/update; user read.
INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r
JOIN permissions p ON (p.action, p.resource) IN (
  ('create',  'workspace'),
  ('read',    'workspace'),
  ('update',  'workspace'),
  ('delete',  'workspace'),
  ('manage',  'workspace'),
  ('manage_members', 'workspace'),
  ('read',    'organization'),
  ('update',  'organization'),
  ('read',    'user')
)
WHERE r.name = 'org_admin' AND r.scope = 'organization'
ON CONFLICT (role_id, permission_id) DO NOTHING;

-- workspace_member: read workspace.
INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r
JOIN permissions p ON (p.action, p.resource) IN (('read', 'workspace'))
WHERE r.name = 'workspace_member' AND r.scope = 'workspace'
ON CONFLICT (role_id, permission_id) DO NOTHING;

-- viewer: read workspace + read organization (read-only).
INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r
JOIN permissions p ON (p.action, p.resource) IN (
  ('read', 'workspace'),
  ('read', 'organization')
)
WHERE r.name = 'viewer' AND r.scope = 'workspace'
ON CONFLICT (role_id, permission_id) DO NOTHING;

COMMIT;
