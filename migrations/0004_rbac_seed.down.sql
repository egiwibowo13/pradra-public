-- 0004_rbac_seed.down.sql
-- Remove seeded role_permissions, roles, and permissions (P-014).
-- Only predefined (is_custom = false) roles and the seeded permissions are
-- removed; custom roles/permissions added later are left untouched.
BEGIN;

DELETE FROM role_permissions
WHERE role_id IN (
    SELECT id FROM roles
    WHERE is_custom = false
      AND name IN ('platform_admin', 'org_admin', 'workspace_member', 'viewer')
);

DELETE FROM roles
WHERE is_custom = false
  AND name IN ('platform_admin', 'org_admin', 'workspace_member', 'viewer');

DELETE FROM permissions
WHERE (action, resource) IN (
    ('create',  'organization'),
    ('read',    'organization'),
    ('update',  'organization'),
    ('delete',  'organization'),
    ('manage',  'organization'),
    ('create',  'workspace'),
    ('read',    'workspace'),
    ('update',  'workspace'),
    ('delete',  'workspace'),
    ('manage',  'workspace'),
    ('manage_members', 'workspace'),
    ('read',    'user'),
    ('manage',  'user'),
    ('admin',   'platform')
);

COMMIT;
