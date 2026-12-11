-- Reverse P-122 plugin system.
BEGIN;

DELETE FROM role_permissions
WHERE permission_id IN (SELECT id FROM permissions WHERE resource = 'plugin');
DELETE FROM permissions WHERE resource = 'plugin';

DROP TABLE IF EXISTS plugin_grants;
DROP TABLE IF EXISTS plugin_versions;
DROP TABLE IF EXISTS plugins;

COMMIT;
