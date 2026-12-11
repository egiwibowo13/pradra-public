-- Revert multi-currency plan pricing (P-195). Restores the single
-- display_price_usd column from the IDR price row (its current amount, e.g. the
-- repriced 150000 for `pro`, not the original mislabeled 99 — the up-migration's
-- reinterpretation is not losslessly reversible), then drops plan_prices.
BEGIN;

ALTER TABLE subscription_plans ADD COLUMN display_price_usd numeric;

UPDATE subscription_plans p
SET display_price_usd = pp.amount
FROM plan_prices pp
WHERE pp.plan_id = p.id AND lower(pp.currency) = 'idr';

DROP TABLE plan_prices;

COMMIT;
