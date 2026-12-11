-- Generative Evaluation & Safety (P-142). Generative capabilities have no single
-- accuracy number, but the acceptance-criteria gate (P-051) stays the SAME shape:
-- rules over named numeric metrics. This migration adds the storage the
-- generative evaluation runner reads/writes so it can produce those metrics, plus
-- the per-capability judge + content-filter configuration.
--
-- Four tables, all scoped by capability_id (like capability_prompts, not by
-- workspace_id) and ON DELETE CASCADE with the capability:
--   1. capability_golden_sets     — versioned curated eval data (one active).
--   2. generative_golden_examples — the input+reference rows of a golden set.
--   3. generative_eval_configs    — judge adapter + versioned rubric + content
--                                    filter config, one row per capability.
--   4. generative_eval_runs       — one evaluation run's report + judge/rubric
--                                    version snapshot; the gate reads the latest
--                                    succeeded run for a (capability, prompt_version).
BEGIN;

-- 1. Golden sets: curated inputs + reference outputs, versioned like prompts so a
-- run records exactly which set it scored against. Exactly one active per capability.
CREATE TABLE capability_golden_sets (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    capability_id uuid NOT NULL REFERENCES ai_capabilities(id) ON DELETE CASCADE,
    -- Auto-incremented per capability by the service (max+1 under a row lock).
    version       integer NOT NULL,
    description   text NOT NULL DEFAULT '',
    active        boolean NOT NULL DEFAULT false,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    created_by    uuid
);

CREATE UNIQUE INDEX idx_capability_golden_sets_cap_version
    ON capability_golden_sets (capability_id, version);
CREATE UNIQUE INDEX idx_capability_golden_sets_active
    ON capability_golden_sets (capability_id)
    WHERE active;

CREATE TRIGGER trg_capability_golden_sets_updated_at
    BEFORE UPDATE ON capability_golden_sets
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

-- 2. Golden examples: one input map + reference output per row. reference is
-- structured (field map) for extraction and a text under a key for generation.
CREATE TABLE generative_golden_examples (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    golden_set_id uuid NOT NULL REFERENCES capability_golden_sets(id) ON DELETE CASCADE,
    inputs        jsonb NOT NULL DEFAULT '{}',
    reference     jsonb NOT NULL DEFAULT '{}',
    created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_generative_golden_examples_set
    ON generative_golden_examples (golden_set_id);

-- 3. Per-capability evaluation config: the judge adapter, the versioned rubric,
-- and the content filter. rubric_version is bumped by the service whenever the
-- rubric text changes, so an eval run records which rubric graded it — the
-- anti-circularity anchor is the golden set (non-LLM), the judge is auxiliary.
-- The content filter (input/output regex patterns) is applied on the serving path
-- and, as safety_flag_rate, during evaluation.
CREATE TABLE generative_eval_configs (
    capability_id    uuid PRIMARY KEY REFERENCES ai_capabilities(id) ON DELETE CASCADE,
    judge_adapter_id uuid REFERENCES model_adapters(id) ON DELETE SET NULL,
    rubric           text NOT NULL DEFAULT '',
    rubric_version   integer NOT NULL DEFAULT 0,
    content_filter   jsonb NOT NULL DEFAULT '{}',
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    updated_by       uuid
);

CREATE TRIGGER trg_generative_eval_configs_updated_at
    BEFORE UPDATE ON generative_eval_configs
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

-- 4. Evaluation runs: the report JSON (whose "metrics" object the P-051 gate
-- reads unchanged), plus the judge model + rubric version that produced it. A run
-- is tied to the exact prompt_version it scored, so activating a prompt version
-- can require a succeeded run for THAT version — prompt edits never deploy
-- unevaluated (docs future/05).
CREATE TABLE generative_eval_runs (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    capability_id      uuid NOT NULL REFERENCES ai_capabilities(id) ON DELETE CASCADE,
    prompt_version     integer NOT NULL,
    golden_set_id      uuid REFERENCES capability_golden_sets(id) ON DELETE SET NULL,
    golden_set_version integer NOT NULL DEFAULT 0,
    status             text NOT NULL DEFAULT 'running'
        CHECK (status IN ('running', 'succeeded', 'failed')),
    report             jsonb NOT NULL DEFAULT '{}',
    judge_model        text NOT NULL DEFAULT '',
    rubric_version     integer NOT NULL DEFAULT 0,
    examples_count     integer NOT NULL DEFAULT 0,
    error              text NOT NULL DEFAULT '',
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    finished_at        timestamptz
);

-- The gate looks up the latest succeeded run for a (capability, prompt_version).
CREATE INDEX idx_generative_eval_runs_cap_version
    ON generative_eval_runs (capability_id, prompt_version, created_at DESC);

CREATE TRIGGER trg_generative_eval_runs_updated_at
    BEFORE UPDATE ON generative_eval_runs
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

COMMENT ON TABLE capability_golden_sets IS
    'Versioned golden evaluation sets for generative capabilities (P-142); one active per capability.';
COMMENT ON TABLE generative_eval_runs IS
    'Generative evaluation runs (P-142); report.metrics feeds the unchanged P-051 acceptance gate.';

COMMIT;
