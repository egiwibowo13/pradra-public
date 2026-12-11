BEGIN;

DROP TABLE IF EXISTS capability_model_pins;
DROP TABLE IF EXISTS model_adapters;

-- Remove the role grants and permission this migration seeded.
DELETE FROM role_permissions
WHERE permission_id IN (
    SELECT id FROM permissions WHERE (action, resource) = ('manage', 'model_adapter')
);
DELETE FROM permissions WHERE (action, resource) = ('manage', 'model_adapter');

COMMIT;
