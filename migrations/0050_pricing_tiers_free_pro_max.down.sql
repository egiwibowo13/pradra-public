BEGIN;

-- Restore the pre-0050 catalog: Regular / Pro / Enterprise.
UPDATE subscription_plans SET is_active = true WHERE code = 'enterprise';

UPDATE subscription_plans
   SET name = 'Regular',
       description = 'Free starter plan for evaluating the platform.'
 WHERE code = 'regular';

UPDATE subscription_plans
   SET description = 'For teams shipping several solutions.'
 WHERE code = 'pro';

-- `max` is only removed when nothing is subscribed to it (org_subscriptions is
-- ON DELETE RESTRICT); otherwise it is deactivated, which keeps those orgs'
-- entitlements intact while dropping it from the catalog.
DELETE FROM plan_prices pp
 USING subscription_plans p
 WHERE pp.plan_id = p.id
   AND p.code = 'max'
   AND NOT EXISTS (SELECT 1 FROM org_subscriptions s WHERE s.plan_id = p.id);

DELETE FROM subscription_plans p
 WHERE p.code = 'max'
   AND NOT EXISTS (SELECT 1 FROM org_subscriptions s WHERE s.plan_id = p.id);

UPDATE subscription_plans SET is_active = false WHERE code = 'max';

COMMIT;
