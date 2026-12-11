BEGIN;

DELETE FROM role_permissions
WHERE permission_id IN (SELECT id FROM permissions WHERE (action, resource) = ('manage', 'budget'));
DELETE FROM permissions WHERE (action, resource) = ('manage', 'budget');

COMMIT;
