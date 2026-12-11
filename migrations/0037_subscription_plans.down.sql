-- Reverse P-190.
BEGIN;

DELETE FROM role_permissions
WHERE permission_id IN (
  SELECT id FROM permissions WHERE (action, resource) = ('manage', 'subscription_plan')
);
DELETE FROM permissions WHERE (action, resource) = ('manage', 'subscription_plan');

DROP TABLE IF EXISTS org_subscriptions;
DROP TABLE IF EXISTS subscription_plans;

COMMIT;
