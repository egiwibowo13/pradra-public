-- Multi-currency plan pricing (P-195). A plan's price stops being a single
-- USD-named number and becomes one operator-set amount per currency. The
-- charge currency is bound to the org's billing currency, which is bound to a
-- gateway that supports it (P-191 registry). No FX conversion: each currency
-- carries its own price. USD rows are simply absent until a USD gateway is
-- wired (dormant) — the structure ships now, USD goes live later with no schema
-- change.
BEGIN;

-- One price per (plan, currency). CASCADE is harmless: plans are soft-deleted
-- (deleted_at), never hard-deleted in normal operation.
CREATE TABLE plan_prices (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    plan_id     uuid NOT NULL REFERENCES subscription_plans(id) ON DELETE CASCADE,
    currency    text NOT NULL,
    amount      numeric NOT NULL DEFAULT 0 CHECK (amount >= 0),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX idx_plan_prices_plan_currency
    ON plan_prices (plan_id, lower(currency));

CREATE TRIGGER trg_plan_prices_updated_at
    BEFORE UPDATE ON plan_prices
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

COMMENT ON TABLE plan_prices IS
    'Per-currency plan price (P-195). Authority for the checkout charge amount. No FX — each currency has its own operator-set amount. Absent currency = plan not purchasable in that currency (contact sales).';

-- Backfill: the old display_price_usd was never really USD — it was passed
-- verbatim to the (IDR) gateway. Reinterpret it as an IDR price. The untouched
-- `pro` seed was 99 (an unusable Rp99); reprice it to a real Rp150,000. A
-- price customized away from 99 is preserved as-is (operator must re-check it).
INSERT INTO plan_prices (plan_id, currency, amount)
SELECT id, 'IDR',
       CASE WHEN code = 'pro' AND display_price_usd = 99 THEN 150000
            ELSE display_price_usd END
FROM subscription_plans
WHERE display_price_usd IS NOT NULL;

ALTER TABLE subscription_plans DROP COLUMN display_price_usd;

COMMIT;
