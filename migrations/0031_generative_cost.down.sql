BEGIN;

DROP TABLE IF EXISTS generative_spend;
DROP TABLE IF EXISTS generative_budgets;

ALTER TABLE prediction_history
    DROP COLUMN IF EXISTS input_tokens,
    DROP COLUMN IF EXISTS output_tokens,
    DROP COLUMN IF EXISTS cost_usd;

COMMIT;
