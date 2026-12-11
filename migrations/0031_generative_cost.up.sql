-- Token & Cost Accounting + Budgets (P-145). LLM inference is metered spend, not
-- just cluster load, so a generative prediction records the tokens it consumed
-- and its USD cost alongside latency, and a capability/org whose monthly budget
-- is exhausted is hard-stopped with the standard 429.
--
-- Three changes:
--   1. Token/cost columns on prediction_history (zero for classic ML).
--   2. generative_budgets  — a monthly USD/token cap per capability or per org.
--   3. generative_spend     — a durable per-period running total per scope, the
--                             async-written backing the synchronous budget check
--                             reads (one indexed row) so enforcement adds no
--                             per-prediction query fan-out.
BEGIN;

-- 1. Per-prediction metered spend. Backfilled to 0 for existing rows; classic ML
-- predictions keep 0 forever (only generative capabilities meter tokens).
ALTER TABLE prediction_history
    ADD COLUMN input_tokens  integer NOT NULL DEFAULT 0,
    ADD COLUMN output_tokens integer NOT NULL DEFAULT 0,
    ADD COLUMN cost_usd       numeric(12, 6) NOT NULL DEFAULT 0;

-- 2. Budgets. Exactly one of capability_id / org_id is set (scope decides which);
-- a capability budget caps one capability, an org budget caps the whole org.
CREATE TABLE generative_budgets (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    scope         text NOT NULL CHECK (scope IN ('capability', 'org')),
    capability_id uuid REFERENCES ai_capabilities(id) ON DELETE CASCADE,
    org_id        uuid REFERENCES organizations(id) ON DELETE CASCADE,
    -- Reset cadence. Monthly is the launch cadence (docs future/05); the column
    -- lets a shorter window arrive without a schema change.
    period        text NOT NULL DEFAULT 'monthly' CHECK (period IN ('monthly')),
    -- Caps. NULL means "not capped on this dimension"; a budget must cap at least
    -- one (enforced by the service). limit_usd trips the cost budget, limit_tokens
    -- the token budget.
    limit_usd     numeric(12, 4),
    limit_tokens  bigint,
    enabled       boolean NOT NULL DEFAULT true,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    created_by    uuid,
    updated_by    uuid,
    -- The scope's target column must match the scope, and be present.
    CONSTRAINT generative_budgets_scope_target CHECK (
        (scope = 'capability' AND capability_id IS NOT NULL AND org_id IS NULL) OR
        (scope = 'org'        AND org_id IS NOT NULL AND capability_id IS NULL)
    )
);

-- One budget per capability and one per org (the enabled one enforced). A partial
-- unique index over the target keeps a second budget from silently shadowing.
CREATE UNIQUE INDEX idx_generative_budgets_capability
    ON generative_budgets (capability_id) WHERE scope = 'capability';
CREATE UNIQUE INDEX idx_generative_budgets_org
    ON generative_budgets (org_id) WHERE scope = 'org';

CREATE TRIGGER trg_generative_budgets_updated_at
    BEFORE UPDATE ON generative_budgets
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

-- 3. Per-period spend counter. period_start is the first day of the billing
-- window (month), so a new month is a new row starting at 0 — the budget "resets"
-- simply by the check reading a period_start that has no accumulated row yet.
CREATE TABLE generative_spend (
    scope        text NOT NULL CHECK (scope IN ('capability', 'org')),
    scope_id     uuid NOT NULL,
    period_start date NOT NULL,
    tokens       bigint NOT NULL DEFAULT 0,
    cost_usd     numeric(14, 6) NOT NULL DEFAULT 0,
    updated_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (scope, scope_id, period_start)
);

COMMENT ON TABLE generative_budgets IS
    'Monthly token/cost budgets per capability or org (P-145); exhaustion hard-stops the generative serving path with 429.';
COMMENT ON TABLE generative_spend IS
    'Durable per-period metered spend per scope (P-145); the async-written backing the synchronous budget check reads.';

COMMIT;
