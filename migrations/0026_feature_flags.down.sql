-- Reverse 0026_feature_flags.up.sql.
BEGIN;

DELETE FROM role_permissions
WHERE permission_id IN (
    SELECT id FROM permissions WHERE (action, resource) = ('manage', 'feature_flag')
);
DELETE FROM permissions WHERE (action, resource) = ('manage', 'feature_flag');

DROP TABLE IF EXISTS org_feature_flags;
DROP TABLE IF EXISTS feature_flags;

COMMIT;
