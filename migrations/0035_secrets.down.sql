BEGIN;

DELETE FROM role_permissions
WHERE permission_id IN (SELECT id FROM permissions WHERE (action, resource) = ('manage', 'secrets'));
DELETE FROM permissions WHERE (action, resource) = ('manage', 'secrets');

ALTER TABLE connectors DROP COLUMN IF EXISTS secret_id;
ALTER TABLE model_adapters DROP COLUMN IF EXISTS secret_id;

DROP TABLE IF EXISTS secrets;

COMMIT;
