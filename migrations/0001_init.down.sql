-- 0001_init.down.sql
-- Reverses 0001_init.up.sql. Drops tables in reverse dependency order and the
-- shared trigger function last. Safe to re-run via migrate down.

BEGIN;

DROP TABLE IF EXISTS audit_logs;
DROP TABLE IF EXISTS api_tokens;
DROP TABLE IF EXISTS user_roles;
DROP TABLE IF EXISTS workspace_members;
DROP TABLE IF EXISTS workspaces;
DROP TABLE IF EXISTS role_permissions;
DROP TABLE IF EXISTS permissions;
DROP TABLE IF EXISTS roles;
DROP TABLE IF EXISTS organizations;
DROP TABLE IF EXISTS users;

DROP FUNCTION IF EXISTS aiforge_set_updated_at();

COMMIT;
