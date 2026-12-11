BEGIN;

DELETE FROM role_permissions
WHERE permission_id IN (SELECT id FROM permissions WHERE (action, resource) = ('manage', 'finetune'));
DELETE FROM permissions WHERE (action, resource) = ('manage', 'finetune');

DROP TABLE IF EXISTS finetune_jobs;
DROP TABLE IF EXISTS finetune_consents;

COMMIT;
