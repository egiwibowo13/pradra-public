-- Tool workers + the `external` tool backing (P-201, M17 Developer Platform).
--
-- WHY THIS EXISTS. Until now `agenttool` could execute exactly four things:
-- native.predict, native.dataset_stats, connector.sync, and plugin (unwired).
-- None of them can call a DEVELOPER's own business code, so another product
-- cannot use Pradra as its AI backend. This migration adds the storage for a
-- fifth backing, `external`, whose code runs in the DEVELOPER's process on the
-- DEVELOPER's infrastructure — Pradra never holds it.
--
-- WHY A QUEUE AND NOT A CALL. A worker has no address: it sits behind NAT, in a
-- private VPC, or on a laptop. Pradra cannot dial it, so the worker dials
-- Pradra and waits (long-poll). Once there is waiting there must be a queue,
-- and once there is a queue there must be a lease — a worker can die after
-- claiming a job.
--
-- Three tables + two columns on agent_tools + one column on agent_runs:
--   tool_worker_pools — org-scoped; one product = one pool (many replicas).
--   tool_workers      — instances currently connected. Observability only.
--   tool_jobs         — the queue, with lease and attempt accounting.
--
-- The dispatch policy chain (allowlist → arg schema → RBAC → side-effect gate)
-- is NOT touched by this migration or by the code that reads these tables:
-- a job row only ever exists AFTER all four gates have passed.
BEGIN;

CREATE TABLE tool_worker_pools (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id       uuid NOT NULL REFERENCES organizations(id) ON DELETE RESTRICT,

    name         text NOT NULL,
    description  text NOT NULL DEFAULT '',

    -- A disabled pool refuses registration and dispatch, but keeps its tools
    -- and their grants — the reversible off-switch, mirroring agent_tools.status.
    status       text NOT NULL DEFAULT 'active'
                 CHECK (status IN ('active', 'disabled')),

    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    created_by   uuid,
    updated_by   uuid,
    deleted_at   timestamptz
);

-- The SDK addresses a pool by name, so names are unique within a live org.
CREATE UNIQUE INDEX idx_tool_worker_pools_org_name
    ON tool_worker_pools (org_id, lower(name))
    WHERE deleted_at IS NULL;

CREATE TRIGGER trg_tool_worker_pools_updated_at
    BEFORE UPDATE ON tool_worker_pools
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

-- One row per connected worker process. Purely observability: which instances
-- are up, which SDK version, what they claim to serve. Nothing dispatches off
-- this table — a job is claimed by whoever polls, not routed to a row here.
CREATE TABLE tool_workers (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    pool_id      uuid NOT NULL REFERENCES tool_worker_pools(id) ON DELETE CASCADE,

    -- Stable per-process id chosen by the SDK (hostname+pid+random). Reconnects
    -- update the same row instead of leaking one row per restart.
    instance_id  text NOT NULL,
    sdk_version  text NOT NULL DEFAULT '',
    tool_names   text[] NOT NULL DEFAULT '{}',

    last_seen_at timestamptz NOT NULL DEFAULT now(),
    created_at   timestamptz NOT NULL DEFAULT now(),

    UNIQUE (pool_id, instance_id)
);

CREATE INDEX idx_tool_workers_pool_seen ON tool_workers (pool_id, last_seen_at DESC);

-- The queue. One row = one dispatched tool call awaiting a worker.
CREATE TABLE tool_jobs (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    pool_id       uuid NOT NULL REFERENCES tool_worker_pools(id) ON DELETE CASCADE,
    tool_id       uuid NOT NULL REFERENCES agent_tools(id) ON DELETE RESTRICT,

    -- Denormalized so a claim response needs no join and so the trace stays
    -- readable after a tool is renamed.
    tool_name     text NOT NULL,
    args          jsonb NOT NULL DEFAULT '{}'::jsonb,

    -- D6: the caller-supplied opaque tenant/user blob. Pradra never interprets
    -- it and it is NEVER rendered into a prompt or offered as a tool argument —
    -- the model can neither read nor forge it. Handlers scope with this.
    principal     jsonb,

    -- Correlation back to the run whose step produced this call.
    run_id        uuid,

    status        text NOT NULL DEFAULT 'pending'
                  CHECK (status IN ('pending', 'running', 'succeeded', 'failed')),

    -- Attempt accounting. max_attempts is set by the service FROM THE TOOL'S
    -- SIDE-EFFECT CLASS: read_only may be retried, reversible_write and
    -- consequential never are (max_attempts = 1). Pradra cannot know whether a
    -- side effect already landed before the worker died, so a blind retry could
    -- mean refunding twice.
    attempt       integer NOT NULL DEFAULT 0,
    max_attempts  integer NOT NULL DEFAULT 1 CHECK (max_attempts >= 1),

    -- Set when claimed; a lapsed lease returns the job to pending (read_only) or
    -- fails it. Heartbeats extend it for long handlers.
    lease_expires_at timestamptz,
    claimed_by       text,

    result        jsonb,
    error         text NOT NULL DEFAULT '',

    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    finished_at   timestamptz
);

-- The claim query: oldest pending job in a pool. Partial index keeps it small —
-- a finished queue costs nothing to scan.
CREATE INDEX idx_tool_jobs_claim
    ON tool_jobs (pool_id, created_at)
    WHERE status = 'pending';

-- The lease reaper's scan.
CREATE INDEX idx_tool_jobs_lease
    ON tool_jobs (lease_expires_at)
    WHERE status = 'running';

CREATE INDEX idx_tool_jobs_run ON tool_jobs (run_id) WHERE run_id IS NOT NULL;

CREATE TRIGGER trg_tool_jobs_updated_at
    BEFORE UPDATE ON tool_jobs
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

-- ── agent_tools gains the external backing ───────────────────────────────────

-- managed_by = 'sdk' marks a tool auto-registered from a worker manifest.
-- SDK-managed fields are read-only in the console so a console edit is never
-- silently overwritten by the next worker connect (P-200 D2).
ALTER TABLE agent_tools
    ADD COLUMN managed_by text NOT NULL DEFAULT 'console'
    CHECK (managed_by IN ('console', 'sdk'));

ALTER TABLE agent_tools
    ADD COLUMN worker_pool_id uuid REFERENCES tool_worker_pools(id) ON DELETE RESTRICT;

CREATE INDEX idx_agent_tools_worker_pool
    ON agent_tools (worker_pool_id) WHERE worker_pool_id IS NOT NULL;

-- Widen the backing whitelist. 'external' = executed by developer code:
--   backing_ref {"transport":"worker","pool":"<name>"}   (P-201)
--   backing_ref {"transport":"webhook","url":"https://…"} (P-206, not yet)
ALTER TABLE agent_tools DROP CONSTRAINT agent_tools_backing_check;
ALTER TABLE agent_tools ADD CONSTRAINT agent_tools_backing_check
    CHECK (backing IN ('native', 'connector', 'plugin', 'external'));

-- ── agent_runs carries the principal ─────────────────────────────────────────

-- D6: one agent capability serves every customer of the product, so the
-- product's own end-user identity must ride the run and reach every dispatch.
ALTER TABLE agent_runs ADD COLUMN principal jsonb;

-- ── permission ───────────────────────────────────────────────────────────────

-- Same grant shape as manage:agent_tool (0041): platform_admin + org_admin.
INSERT INTO permissions (action, resource, description) VALUES
  ('manage', 'tool_worker', 'Manage the organization''s tool worker pools and their registered external tools')
ON CONFLICT (action, resource) DO NOTHING;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r CROSS JOIN permissions p
WHERE r.name = 'platform_admin' AND r.scope = 'platform'
  AND (p.action, p.resource) = ('manage', 'tool_worker')
ON CONFLICT (role_id, permission_id) DO NOTHING;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r
JOIN permissions p ON (p.action, p.resource) = ('manage', 'tool_worker')
WHERE r.name = 'org_admin' AND r.scope = 'organization'
ON CONFLICT (role_id, permission_id) DO NOTHING;

COMMENT ON TABLE tool_worker_pools IS
    'Tool worker pools (P-201): one product = one pool. Workers connect outbound; Pradra never dials them.';
COMMENT ON TABLE tool_workers IS
    'Connected worker instances (P-201). Observability only — jobs are claimed by whoever polls, never routed to a row here.';
COMMENT ON TABLE tool_jobs IS
    'External tool call queue (P-201). A row exists only AFTER allowlist/schema/RBAC/side-effect gates passed.';
COMMENT ON COLUMN tool_jobs.principal IS
    'D6 opaque caller-supplied tenant/user blob. Never rendered into a prompt, never a tool argument.';
COMMENT ON COLUMN tool_jobs.max_attempts IS
    'Derived from the tool side-effect class: >1 only for read_only. Write tools are never blindly retried.';

COMMIT;
