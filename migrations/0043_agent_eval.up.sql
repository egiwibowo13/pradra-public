-- Agent Evaluation (P-162). Golden GOAL sets — known goals with expected
-- outcomes — scored into named numeric metrics (task_success_rate, avg_steps,
-- avg_cost_usd, violation_count) that the UNCHANGED P-051 acceptance gate
-- reads. An agent that fails its golden goal set cannot activate (publish).
--
-- Mirrors the generative golden sets (0030) but goal-shaped: each entry is a
-- {goal, expected} pair driven through the real agent loop in eval mode
-- (side effects never execute, approvals never park).
BEGIN;

CREATE TABLE agent_golden_sets (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    capability_id      uuid NOT NULL REFERENCES ai_capabilities(id) ON DELETE CASCADE,
    version            integer NOT NULL,
    description        text NOT NULL DEFAULT '',

    -- [{"goal": {...}, "expected": {...}}, ...] — immutable once written; a
    -- change is a new version (the golden set is the non-LLM anchor, P-142).
    goals              jsonb NOT NULL,

    active             boolean NOT NULL DEFAULT false,

    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    created_by         uuid
);

CREATE UNIQUE INDEX idx_agent_golden_sets_cap_version
    ON agent_golden_sets (capability_id, version);
-- At most one active set per capability.
CREATE UNIQUE INDEX idx_agent_golden_sets_active
    ON agent_golden_sets (capability_id)
    WHERE active;

CREATE TRIGGER trg_agent_golden_sets_updated_at
    BEFORE UPDATE ON agent_golden_sets
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

CREATE TABLE agent_eval_runs (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    capability_id      uuid NOT NULL REFERENCES ai_capabilities(id) ON DELETE CASCADE,
    -- RESTRICT: the run's report is only meaningful with the set it scored.
    golden_set_id      uuid NOT NULL REFERENCES agent_golden_sets(id) ON DELETE RESTRICT,
    golden_set_version integer NOT NULL,

    status             text NOT NULL DEFAULT 'running'
                       CHECK (status IN ('running', 'succeeded', 'failed')),
    -- report.metrics is what the acceptance gate reads — P-051 shape.
    report             jsonb,
    goals_count        integer NOT NULL DEFAULT 0,
    error              text NOT NULL DEFAULT '',

    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    finished_at        timestamptz
);

CREATE INDEX idx_agent_eval_runs_capability
    ON agent_eval_runs (capability_id, created_at DESC);

CREATE TRIGGER trg_agent_eval_runs_updated_at
    BEFORE UPDATE ON agent_eval_runs
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

COMMENT ON TABLE agent_golden_sets IS
    'Golden goal sets (P-162): known goals + expected outcomes; the pre-publish evidence for agent capabilities.';

COMMIT;
