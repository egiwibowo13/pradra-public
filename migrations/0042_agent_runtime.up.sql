-- Agent Runtime, Guardrails & Traces (P-161). A new capability type `agent`:
-- an LLM-backed plan → tool → observe loop that runs until it emits an output
-- validating against the capability's output contract, or a guardrail stops
-- it. Three tables:
--
-- agent_configs — per-capability agent configuration: the planner system
--                 prompt, the guardrail limits (all NOT NULL or explicitly
--                 uncapped — guardrails are launch scope, not polish), and the
--                 `active` publish switch flipped only through the P-162
--                 golden-goal gate.
-- agent_runs    — one goal-shaped execution. Carries the pinned model
--                 identifier (lineage), the budget actually spent, and the
--                 guardrail-violation count.
-- agent_steps   — the full trace: every plan, proposed tool call, observation
--                 and finalize, in order. A run without a trace does not
--                 exist — steps are persisted synchronously as run STATE (the
--                 approval flow resumes from them), not as best-effort logs.
BEGIN;

-- 1. Admit the agent capability type (same widen as 0029 for generative).
ALTER TABLE ai_capabilities DROP CONSTRAINT ai_capabilities_type_check;
ALTER TABLE ai_capabilities ADD CONSTRAINT ai_capabilities_type_check
    CHECK (type IN (
        'classification', 'regression', 'forecasting', 'clustering',
        'recommendation', 'anomaly_detection', 'time_series_anomaly',
        'text_generation', 'summarization', 'extraction', 'embedding',
        'agent'
    ));

-- 2. Per-capability agent configuration + guardrails.
CREATE TABLE agent_configs (
    capability_id           uuid PRIMARY KEY REFERENCES ai_capabilities(id) ON DELETE CASCADE,

    -- Trusted planner instructions (the domain half of the loop's system
    -- prompt; the framework half is code-owned). User goal data only ever
    -- fills the goal slot — the P-141 injection-separation rule.
    system_prompt           text NOT NULL DEFAULT '',

    -- Guardrails. Steps here are MODEL TURNS (each turn = one model call that
    -- yields a plan, a tool call, or a finalize attempt).
    max_steps               integer NOT NULL DEFAULT 10
                            CHECK (max_steps > 0 AND max_steps <= 100),
    max_wall_time_seconds   integer NOT NULL DEFAULT 300
                            CHECK (max_wall_time_seconds > 0 AND max_wall_time_seconds <= 3600),
    -- NULL = uncapped (the monthly P-145 budgets still apply on top).
    max_cost_usd_per_run    numeric CHECK (max_cost_usd_per_run > 0),
    max_cost_usd_per_day    numeric CHECK (max_cost_usd_per_day > 0),
    -- Tool cost-weight budget per run; NULL = uncapped.
    max_tool_cost_per_run   numeric CHECK (max_tool_cost_per_run > 0),

    -- reversible_write tools are opt-in per capability; consequential tools
    -- ALWAYS require approval regardless of this flag (enforced in dispatch).
    allow_reversible_write  boolean NOT NULL DEFAULT false,
    -- How long a consequential call may wait for a human before expiring.
    approval_ttl_seconds    integer NOT NULL DEFAULT 86400 CHECK (approval_ttl_seconds > 0),

    -- Long-term memory opt-in (docs/future/06). Config exists; the store
    -- itself is deferred.
    memory_enabled          boolean NOT NULL DEFAULT false,

    -- The publish switch: API-triggered runs require active = true, and
    -- activation runs the P-162 golden-goal gate (P-051 shape). Evaluation
    -- runs bypass it — an unpublished agent must be evaluable.
    active                  boolean NOT NULL DEFAULT false,

    created_at              timestamptz NOT NULL DEFAULT now(),
    updated_at              timestamptz NOT NULL DEFAULT now(),
    updated_by              uuid
);

CREATE TRIGGER trg_agent_configs_updated_at
    BEFORE UPDATE ON agent_configs
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

-- 3. Runs.
CREATE TABLE agent_runs (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id             uuid NOT NULL REFERENCES organizations(id) ON DELETE RESTRICT,
    workspace_id       uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    capability_id      uuid NOT NULL REFERENCES ai_capabilities(id) ON DELETE CASCADE,

    status             text NOT NULL DEFAULT 'queued'
                       CHECK (status IN ('queued', 'running', 'awaiting_approval',
                                         'succeeded', 'failed', 'expired', 'cancelled')),

    -- The contract-validated goal input, and the contract-validated result.
    goal               jsonb NOT NULL DEFAULT '{}'::jsonb,
    result             jsonb,

    -- The EXACT pinned model that drove the loop (P-140 lineage anchor).
    model_identifier   text NOT NULL DEFAULT '',
    -- Evaluation runs (P-162) never execute side effects and never park.
    eval_mode          boolean NOT NULL DEFAULT false,

    -- Budget actually spent, updated as the loop progresses.
    turns              integer NOT NULL DEFAULT 0,
    input_tokens       integer NOT NULL DEFAULT 0,
    output_tokens      integer NOT NULL DEFAULT 0,
    cost_usd           numeric NOT NULL DEFAULT 0,
    tool_cost_weight   numeric NOT NULL DEFAULT 0,
    -- Guardrail violations observed (unknown tool, invalid args, permission
    -- denied). The P-162 eval metric and monitoring gauge read this.
    violations         integer NOT NULL DEFAULT 0,

    error              text NOT NULL DEFAULT '',

    created_by         uuid REFERENCES users(id) ON DELETE SET NULL,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    started_at         timestamptz,
    finished_at        timestamptz
);

CREATE INDEX idx_agent_runs_capability ON agent_runs (capability_id, created_at DESC);
CREATE INDEX idx_agent_runs_workspace  ON agent_runs (workspace_id, created_at DESC);

CREATE TRIGGER trg_agent_runs_updated_at
    BEFORE UPDATE ON agent_runs
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

-- 4. Steps — the trace.
CREATE TABLE agent_steps (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    run_id             uuid NOT NULL REFERENCES agent_runs(id) ON DELETE CASCADE,
    seq                integer NOT NULL,

    kind               text NOT NULL
                       CHECK (kind IN ('plan', 'tool_call', 'observation', 'finalize')),
    -- succeeded is the normal state. awaiting_approval parks a consequential
    -- tool_call; approved/rejected/expired record how the park resolved.
    status             text NOT NULL DEFAULT 'succeeded'
                       CHECK (status IN ('succeeded', 'failed', 'awaiting_approval',
                                         'approved', 'rejected', 'expired')),

    tool_id            uuid REFERENCES agent_tools(id) ON DELETE SET NULL,
    tool_name          text NOT NULL DEFAULT '',

    -- Redacted (P-160 Redact) — credentials never enter the trace.
    input              jsonb,
    output             jsonb,

    input_tokens       integer NOT NULL DEFAULT 0,
    output_tokens      integer NOT NULL DEFAULT 0,
    cost_weight        numeric NOT NULL DEFAULT 0,
    cost_usd           numeric NOT NULL DEFAULT 0,
    violation          boolean NOT NULL DEFAULT false,
    error              text NOT NULL DEFAULT '',

    -- Approval parking (consequential tool calls only).
    expires_at         timestamptz,
    approved_by        uuid REFERENCES users(id) ON DELETE SET NULL,

    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),

    UNIQUE (run_id, seq)
);

CREATE INDEX idx_agent_steps_run ON agent_steps (run_id, seq);
-- The approval-expiry sweep reads exactly this predicate.
CREATE INDEX idx_agent_steps_expiring
    ON agent_steps (expires_at)
    WHERE status = 'awaiting_approval';

CREATE TRIGGER trg_agent_steps_updated_at
    BEFORE UPDATE ON agent_steps
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

COMMENT ON TABLE agent_runs IS
    'Agent runs (P-161): goal-shaped executions of an agent capability. The trace in agent_steps is mandatory — no trace, no run.';
COMMENT ON COLUMN agent_steps.approved_by IS
    'Recorded human approval for a consequential tool call. The approver''s permission is re-checked at approval time (P-083 rule).';

COMMIT;
