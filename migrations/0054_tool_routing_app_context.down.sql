-- Reverse P-206: routing metadata, the per-turn tool budget, the recorded app
-- context, and the descriptor registry.
--
-- Dropping these returns the loop to "offer every granted tool", which is what
-- it did before this migration — behaviour, not data, is what is lost.
BEGIN;

DROP TABLE IF EXISTS app_context_descriptors;

ALTER TABLE agent_runs
    DROP COLUMN IF EXISTS app_context;

ALTER TABLE agent_configs
    DROP COLUMN IF EXISTS max_tools_per_turn;

ALTER TABLE agent_tools
    DROP COLUMN IF EXISTS routing_keywords,
    DROP COLUMN IF EXISTS routing_patterns,
    DROP COLUMN IF EXISTS routing_priority,
    DROP COLUMN IF EXISTS routing_fallback;

COMMIT;
