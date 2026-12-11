BEGIN;

-- Public pricing catalog becomes Free / Pro / Max (P-190 catalog data only —
-- no schema change). Max replaces Enterprise as the top tier: unlimited
-- entitlements, but self-serve priced (Rp500,000/mo) instead of contact-sales,
-- so every tier on the landing page has a real price.

-- 1. `regular` is renamed for display only. The CODE must stay `regular`:
--    billing.freePlanCode hardcodes it as the cancel/final-renewal downgrade
--    target, and it is the is_default plan new orgs auto-subscribe to.
UPDATE subscription_plans
   SET name = 'Free',
       description = 'Start free and take one solution all the way to production.'
 WHERE code = 'regular';

UPDATE subscription_plans
   SET description = 'For teams shipping several solutions into production.'
 WHERE code = 'pro';

-- 2. New top tier. Empty `limits` = unlimited on every entitlement key (an
--    absent key is unlimited by P-190 semantics), priced in IDR.
--    Written as insert-if-absent + update rather than ON CONFLICT: the code
--    uniqueness index is partial (lower(code) WHERE deleted_at IS NULL), which
--    plain `ON CONFLICT (code)` cannot infer.
INSERT INTO subscription_plans (code, name, description, limits, is_default, is_active, sort_order)
SELECT 'max', 'Max', 'Unlimited solutions, capabilities and workspaces.', '{}', false, true, 3
WHERE NOT EXISTS (
    SELECT 1 FROM subscription_plans WHERE lower(code) = 'max' AND deleted_at IS NULL
);

UPDATE subscription_plans
   SET name = 'Max',
       description = 'Unlimited solutions, capabilities and workspaces.',
       limits = '{}',
       is_active = true,
       sort_order = 3
 WHERE lower(code) = 'max' AND deleted_at IS NULL;

INSERT INTO plan_prices (plan_id, currency, amount)
SELECT p.id, 'IDR', 500000
  FROM subscription_plans p
 WHERE lower(p.code) = 'max' AND p.deleted_at IS NULL
   AND NOT EXISTS (
       SELECT 1 FROM plan_prices pp
        WHERE pp.plan_id = p.id AND lower(pp.currency) = 'idr'
   );

UPDATE plan_prices pp
   SET amount = 500000
  FROM subscription_plans p
 WHERE pp.plan_id = p.id AND lower(p.code) = 'max' AND lower(pp.currency) = 'idr';

-- 3. Retire Enterprise. Deactivated, NOT deleted: an org already subscribed to
--    it keeps its row and its (unlimited) entitlements — limits are read live
--    from the plan, so nothing changes for them — while it disappears from the
--    public catalog and the default admin list. Deleting it would break the
--    org_subscriptions FK (ON DELETE RESTRICT).
UPDATE subscription_plans SET is_active = false WHERE code = 'enterprise';

COMMIT;
