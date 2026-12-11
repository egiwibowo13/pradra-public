-- AI Workflow engine (P-121). Compose deployed AI Capabilities into a DAG that
-- solves a larger business process. Four tables:
--
-- workflows        — one per business process in a workspace. Holds the schedule
--                    trigger state and a pointer to the current version.
-- workflow_versions — an immutable, versioned definition (JSON DAG). Editing a
--                    workflow creates a new version; a run pins the version it
--                    started with, so a definition change never rewrites a run in
--                    flight. validation_status is the P-089 philosophy applied to
--                    workflows: the graph is validated at save time, and an
--                    `invalid` version refuses to start new runs.
-- workflow_runs    — one orchestration of a workflow version. Snapshots the
--                    version and each capability's active deployment at start
--                    (the P-081/P-088 snapshot lesson).
-- workflow_step_runs — one step of a run. Append-only per (run, step); carries the
--                    idempotency key that keeps a retried external action from
--                    double-creating a side effect.
--
-- Workflows orchestrate capabilities, they do not replace them: every capability
-- step is an invocation of a capability that is already deployed and already has
-- a contract (docs/future/02-ai-workflow.md).
BEGIN;

CREATE TABLE workflows (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id       uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name               text NOT NULL,
    description        text NOT NULL DEFAULT '',

    -- disabled workflows still accept a manual run (same rule as retraining
    -- policies): turning automation off must not remove the button. archived is
    -- a soft retirement that also refuses manual runs.
    status             text NOT NULL DEFAULT 'active'
                       CHECK (status IN ('active', 'disabled', 'archived')),

    -- Pointer to the version new runs pin. NULL until the first version is saved.
    current_version_id uuid,

    -- Schedule trigger (fixed interval, same approach as retraining policies,
    -- P-083). Event and API triggers carry no schedule state.
    schedule_enabled   boolean NOT NULL DEFAULT false,
    schedule_interval  interval,
    next_run_at        timestamptz,
    last_run_at        timestamptz,

    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    updated_by         uuid,
    deleted_at         timestamptz
);

-- Names are unique within a live workspace.
CREATE UNIQUE INDEX idx_workflows_workspace_name
    ON workflows (workspace_id, lower(name))
    WHERE deleted_at IS NULL;
-- The scheduler sweep reads exactly this predicate.
CREATE INDEX idx_workflows_due
    ON workflows (next_run_at)
    WHERE status = 'active' AND schedule_enabled AND deleted_at IS NULL;

CREATE TRIGGER trg_workflows_updated_at
    BEFORE UPDATE ON workflows
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

CREATE TABLE workflow_versions (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workflow_id        uuid NOT NULL REFERENCES workflows(id) ON DELETE CASCADE,
    version            integer NOT NULL,

    -- The DAG: steps, their type-specific config, and the field mappings between
    -- them. Opaque to Postgres; the Go module owns its shape.
    definition         jsonb NOT NULL,

    validation_status  text NOT NULL DEFAULT 'valid'
                       CHECK (validation_status IN ('valid', 'invalid')),
    -- Per-issue detail when a saved definition failed validation, so the editor
    -- can point at the offending step/field rather than a bare boolean.
    validation_errors  jsonb,

    created_at         timestamptz NOT NULL DEFAULT now(),
    created_by         uuid,

    UNIQUE (workflow_id, version)
);

-- The pointer from workflows to its current version, added after both tables
-- exist so the FK can be declared. ON DELETE SET NULL, not CASCADE: dropping a
-- version must not delete the workflow.
ALTER TABLE workflows
    ADD CONSTRAINT fk_workflows_current_version
    FOREIGN KEY (current_version_id) REFERENCES workflow_versions(id) ON DELETE SET NULL;

CREATE TABLE workflow_runs (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workflow_id        uuid NOT NULL REFERENCES workflows(id) ON DELETE CASCADE,
    -- RESTRICT, not CASCADE: a run pins its version, and the version is the only
    -- record of what the run actually executed.
    workflow_version_id uuid NOT NULL REFERENCES workflow_versions(id) ON DELETE RESTRICT,
    workspace_id       uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,

    trigger            text NOT NULL
                       CHECK (trigger IN ('api', 'schedule', 'event')),
    status             text NOT NULL DEFAULT 'queued'
                       CHECK (status IN ('queued', 'running', 'awaiting_approval',
                                         'succeeded', 'failed', 'expired', 'cancelled')),

    -- The trigger payload the run started with.
    input              jsonb NOT NULL DEFAULT '{}'::jsonb,
    -- Deployment + artifact snapshot per capability step, frozen at start so a
    -- long run never mixes two model versions.
    snapshot           jsonb NOT NULL DEFAULT '{}'::jsonb,
    -- The output of the terminal step(s), for a caller reading the result.
    outputs            jsonb,
    -- The step key currently executing or parked, for observability.
    current_step_key   text NOT NULL DEFAULT '',
    error              text NOT NULL DEFAULT '',

    created_by         uuid REFERENCES users(id) ON DELETE SET NULL,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    started_at         timestamptz,
    finished_at        timestamptz
);

CREATE INDEX idx_workflow_runs_workflow
    ON workflow_runs (workflow_id, created_at DESC);
CREATE INDEX idx_workflow_runs_workspace
    ON workflow_runs (workspace_id, created_at DESC);

CREATE TRIGGER trg_workflow_runs_updated_at
    BEFORE UPDATE ON workflow_runs
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

CREATE TABLE workflow_step_runs (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    run_id             uuid NOT NULL REFERENCES workflow_runs(id) ON DELETE CASCADE,

    step_key           text NOT NULL,
    step_type          text NOT NULL
                       CHECK (step_type IN ('capability', 'condition',
                                            'external_action', 'approval', 'transform')),
    status             text NOT NULL DEFAULT 'pending'
                       CHECK (status IN ('pending', 'running', 'succeeded', 'failed',
                                         'awaiting_approval', 'expired', 'skipped', 'cancelled')),

    input              jsonb,
    output             jsonb,
    -- Attempts made on this step; incremented by the per-step retry policy.
    attempt            integer NOT NULL DEFAULT 0,
    -- Stable across retries of one step, so an idempotent external action that
    -- already ran is not run a second time. Never carries a credential (P-085).
    idempotency_key    text NOT NULL,
    error              text NOT NULL DEFAULT '',

    -- Approval steps only: when the park expires into `expired`.
    expires_at         timestamptz,
    approved_by        uuid REFERENCES users(id) ON DELETE SET NULL,

    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    started_at         timestamptz,
    finished_at        timestamptz,

    -- One row per step per run; a retry updates the row and bumps attempt rather
    -- than inserting a duplicate.
    UNIQUE (run_id, step_key)
);

CREATE INDEX idx_workflow_step_runs_run
    ON workflow_step_runs (run_id);
-- The approval-expiry sweep reads exactly this predicate.
CREATE INDEX idx_workflow_step_runs_expiring
    ON workflow_step_runs (expires_at)
    WHERE status = 'awaiting_approval';

CREATE TRIGGER trg_workflow_step_runs_updated_at
    BEFORE UPDATE ON workflow_step_runs
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

COMMENT ON COLUMN workflow_versions.validation_status IS
    'valid → runnable; invalid → refuses new runs until re-validated. Set at save time (P-089 philosophy: fail loudly on save, never row-by-row at run time).';
COMMENT ON COLUMN workflow_step_runs.idempotency_key IS
    'Stable across retries of one step. Passed to an external-action connector so a retried side effect is de-duplicated, never double-created.';

COMMIT;
