-- Subscription Plans & Entitlements (P-190). A platform-level plan catalog
-- (managed by platform_admin) plus one active subscription per org. A plan
-- carries `limits` (JSONB, keys whitelisted in Go) that cap how many of a
-- resource an org may create (entitlement), distinct from usage/token budgets
-- (P-145 budget). New users/orgs auto-subscribe to the single `is_default`
-- plan; paid upgrades are a separate module (P-191) that calls ChangePlan.
--
-- Invariants enforced by DB (§6.1), not just the app: exactly one default
-- plan, exactly one active subscription per org — both via partial unique
-- indexes.
BEGIN;

-- Platform-level catalog: no org_id (a plan is shared across all orgs).
CREATE TABLE subscription_plans (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code                text NOT NULL,
    name                text NOT NULL,
    description         text NOT NULL DEFAULT '',
    -- Resource-count entitlements. Absent/null key = unlimited. Keys are
    -- whitelisted in Go (subscription.limitKeys); adding a key needs no
    -- migration.
    limits              jsonb NOT NULL DEFAULT '{}',
    is_default          boolean NOT NULL DEFAULT false,
    is_active           boolean NOT NULL DEFAULT true,
    -- Display-only sticker price; real billing lives in P-191.
    display_price_usd   numeric,
    sort_order          integer NOT NULL DEFAULT 0,

    created_by          uuid,
    updated_by          uuid,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    deleted_at          timestamptz
);

-- One live plan per code (case-insensitive).
CREATE UNIQUE INDEX idx_subscription_plans_code
    ON subscription_plans (lower(code))
    WHERE deleted_at IS NULL;

-- Exactly one default plan: every row in the index has is_default = true, so a
-- unique index on the column admits at most one.
CREATE UNIQUE INDEX idx_subscription_plans_one_default
    ON subscription_plans (is_default)
    WHERE is_default AND deleted_at IS NULL;

CREATE TRIGGER trg_subscription_plans_updated_at
    BEFORE UPDATE ON subscription_plans
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

-- One active subscription per org, pointing at a live plan. Limits are read
-- live from the plan (not snapshotted here), so a platform_admin raising a
-- plan's limit takes effect immediately for every subscriber.
CREATE TABLE org_subscriptions (
    id                    uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id                uuid NOT NULL REFERENCES organizations(id) ON DELETE RESTRICT,
    plan_id               uuid NOT NULL REFERENCES subscription_plans(id) ON DELETE RESTRICT,
    status                text NOT NULL DEFAULT 'active'
                          CHECK (status IN ('active', 'past_due', 'canceled')),
    current_period_start  timestamptz,
    current_period_end    timestamptz,
    started_at            timestamptz NOT NULL DEFAULT now(),

    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now(),
    deleted_at            timestamptz
);

CREATE UNIQUE INDEX idx_org_subscriptions_one_per_org
    ON org_subscriptions (org_id)
    WHERE deleted_at IS NULL;

CREATE TRIGGER trg_org_subscriptions_updated_at
    BEFORE UPDATE ON org_subscriptions
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

COMMENT ON TABLE subscription_plans IS
    'Platform-level subscription catalog (P-190): resource-count entitlements per plan, managed by platform_admin. Distinct from usage budgets (P-145).';
COMMENT ON TABLE org_subscriptions IS
    'One active subscription per org (P-190). Limits read live from the referenced plan, never snapshotted.';

-- Seed the starter catalog. `regular` is the default new orgs land on.
INSERT INTO subscription_plans (code, name, description, limits, is_default, is_active, display_price_usd, sort_order) VALUES
  ('regular', 'Regular', 'Free starter plan for evaluating the platform.',
   '{"max_solutions":1,"max_capabilities_per_solution":3,"max_workspaces":1}', true, true, 0, 1),
  ('pro', 'Pro', 'For teams shipping several solutions.',
   '{"max_solutions":10,"max_capabilities_per_solution":20,"max_workspaces":5}', false, true, 99, 2),
  ('enterprise', 'Enterprise', 'Unlimited resources; contact sales.',
   '{}', false, true, NULL, 3)
ON CONFLICT DO NOTHING;

-- Permission: manage:subscription_plan — platform_admin only. The catalog is
-- platform-level, so (unlike manage:budget/manage:secrets) it is NOT granted
-- to org_admin. Same grant shape as manage:budget (0036).
INSERT INTO permissions (action, resource, description) VALUES
  ('manage', 'subscription_plan', 'Manage the platform subscription plan catalog and change an org''s plan')
ON CONFLICT (action, resource) DO NOTHING;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r CROSS JOIN permissions p
WHERE r.name = 'platform_admin' AND r.scope = 'platform'
  AND (p.action, p.resource) = ('manage', 'subscription_plan')
ON CONFLICT (role_id, permission_id) DO NOTHING;

COMMIT;
