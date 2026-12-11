-- Agent Tool Registry (P-160). Tools are registered functions an agent
-- capability may call: typed input/output schema (same contract shape as
-- capabilities), a side-effect class, a cost weight, an optional required RBAC
-- permission, and a backing (native | connector | plugin). Dispatch always goes
-- through the Go control plane — the model runtime can request a tool call but
-- never execute one directly, so permissions/guardrails/audit sit on the
-- platform side of the seam (docs/future/06-ai-agent-support.md).
--
-- Two tables:
--   agent_tools       — org-scoped registry rows.
--   agent_tool_grants — the explicit per-capability allowlist. An agent is
--                       granted individual tools, never "all tools".
BEGIN;

CREATE TABLE agent_tools (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id             uuid NOT NULL REFERENCES organizations(id) ON DELETE RESTRICT,

    name               text NOT NULL,
    description        text NOT NULL DEFAULT '',

    -- Typed contract, the same {"inputs":[{name,type,required}]} /
    -- {"outputs":[...]} shape capabilities use, so one field-type whitelist
    -- (P-089) validates both. Tool args are validated against input_schema
    -- BEFORE dispatch; an invalid call is returned to the agent as an
    -- observation, never executed as a guess.
    input_schema       jsonb NOT NULL DEFAULT '{}'::jsonb,
    output_schema      jsonb NOT NULL DEFAULT '{}'::jsonb,

    -- read_only runs freely; reversible_write requires the agent capability
    -- config to opt in; consequential ALWAYS requires human approval (P-161).
    -- A tool without a class cannot exist — the column is NOT NULL by design.
    side_effect_class  text NOT NULL
                       CHECK (side_effect_class IN ('read_only', 'reversible_write', 'consequential')),

    -- Relative cost of one call, drawn down against the run's tool budget.
    cost_weight        numeric NOT NULL DEFAULT 1 CHECK (cost_weight >= 0),

    -- Optional RBAC permission ("action:resource") the run's invoker must hold
    -- for this tool to dispatch; re-checked for the approver at approval time.
    permission         text NOT NULL DEFAULT '',

    -- What executes the call. native = a platform function (predict another
    -- capability, dataset stats); connector = a P-085 connector operation
    -- (credentials never leave the connector module); plugin = an org plugin
    -- run in the isolated runtime (P-122).
    backing            text NOT NULL
                       CHECK (backing IN ('native', 'connector', 'plugin')),
    -- Backing-specific reference, validated at save:
    --   native:    {"kind":"predict","capability_id":"…"} | {"kind":"dataset_stats"}
    --   connector: {"connector_id":"…"}
    --   plugin:    {"name":"…","version":N?}
    backing_ref        jsonb NOT NULL DEFAULT '{}'::jsonb,

    status             text NOT NULL DEFAULT 'enabled'
                       CHECK (status IN ('enabled', 'disabled')),

    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    created_by         uuid,
    updated_by         uuid,
    deleted_at         timestamptz
);

-- Tool names are unique within a live org: the agent addresses a tool by name.
CREATE UNIQUE INDEX idx_agent_tools_org_name
    ON agent_tools (org_id, lower(name))
    WHERE deleted_at IS NULL;

CREATE TRIGGER trg_agent_tools_updated_at
    BEFORE UPDATE ON agent_tools
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

-- The explicit allowlist: which tools ONE agent capability may call. A tool
-- outside this list is not resolvable for that capability, period.
CREATE TABLE agent_tool_grants (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    capability_id      uuid NOT NULL REFERENCES ai_capabilities(id) ON DELETE CASCADE,
    tool_id            uuid NOT NULL REFERENCES agent_tools(id) ON DELETE CASCADE,
    created_at         timestamptz NOT NULL DEFAULT now(),
    created_by         uuid,

    UNIQUE (capability_id, tool_id)
);

CREATE INDEX idx_agent_tool_grants_tool ON agent_tool_grants (tool_id);

-- Permission: manage:agent_tool. Same grant shape as manage:budget (0036) /
-- manage:secrets (0035): platform_admin + org_admin.
INSERT INTO permissions (action, resource, description) VALUES
  ('manage', 'agent_tool', 'Manage the organization''s agent tool registry and per-capability tool grants')
ON CONFLICT (action, resource) DO NOTHING;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r CROSS JOIN permissions p
WHERE r.name = 'platform_admin' AND r.scope = 'platform'
  AND (p.action, p.resource) = ('manage', 'agent_tool')
ON CONFLICT (role_id, permission_id) DO NOTHING;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r
JOIN permissions p ON (p.action, p.resource) = ('manage', 'agent_tool')
WHERE r.name = 'org_admin' AND r.scope = 'organization'
ON CONFLICT (role_id, permission_id) DO NOTHING;

COMMENT ON TABLE agent_tools IS
    'Agent tool registry (P-160): typed, side-effect-classified functions an agent may call. Dispatch is control-plane only.';
COMMENT ON TABLE agent_tool_grants IS
    'Per-capability tool allowlist (P-160). No grant, no dispatch — there is no "all tools".';

COMMIT;
