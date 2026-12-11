-- Retraining (P-083). Two tables:
--
-- retraining_policies — one per capability: which triggers are armed, how often
-- they may fire, and whether a candidate that passes the acceptance gate is
-- promoted automatically or waits for an owner. The safety controls in
-- docs/17 live here (min_interval, max auto-promotions, approval mode).
--
-- retraining_runs — one orchestration of trigger → training → evaluation →
-- acceptance gate → promotion. Append-only history: a run is the audit trail of
-- an automatic production change, so failed and rejected runs are kept, not
-- deleted (docs/17 "Retain Failed Runs").
--
-- Retraining has no pipeline of its own. It submits the same training job,
-- registers the same candidate model, and reuses the same P-050/P-052
-- evaluation + acceptance gate as a hand-driven run — hence the FKs to
-- training_jobs / experiments / models / evaluation_jobs rather than copies of
-- their state.
BEGIN;

CREATE TABLE retraining_policies (
    id                     uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id           uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    capability_id          uuid NOT NULL REFERENCES ai_capabilities(id) ON DELETE CASCADE,

    -- Master switch. Disabled policies still accept a manual trigger: turning
    -- automation off must not take the "retrain now" button away.
    enabled                boolean NOT NULL DEFAULT false,

    schedule_enabled       boolean NOT NULL DEFAULT false,
    -- Fixed-interval schedules only (docs/17 "interval"). Cron and calendar
    -- expressions are a later widening of this column, not a new table.
    schedule_interval      interval,
    next_run_at            timestamptz,

    drift_enabled          boolean NOT NULL DEFAULT false,
    -- Fires when the latest drift run's dataset_drift_score exceeds this.
    -- Higher than the P-082 warning threshold (0.2) on purpose: alerting a
    -- human is cheap, spending a training run is not.
    drift_threshold        double precision NOT NULL DEFAULT 0.25,

    -- Cooldown between runs of any trigger. The single most important safety
    -- control: without it a noisy drift signal retrains in a loop.
    min_interval           interval NOT NULL DEFAULT '24 hours',

    -- Caps automatic promotions in a rolling 24h window. A manual approval is
    -- not counted: a human accepting a model is not runaway automation.
    max_auto_promotions    integer NOT NULL DEFAULT 2
                           CHECK (max_auto_promotions >= 0),

    approval_mode          text NOT NULL DEFAULT 'approval_required'
                           CHECK (approval_mode IN ('automatic', 'approval_required')),

    last_run_at            timestamptz,
    created_at             timestamptz NOT NULL DEFAULT now(),
    updated_at             timestamptz NOT NULL DEFAULT now(),
    updated_by             uuid,
    deleted_at             timestamptz,

    UNIQUE (capability_id)
);

CREATE INDEX idx_retraining_policies_workspace
    ON retraining_policies (workspace_id);
-- The scheduler sweep reads exactly this predicate.
CREATE INDEX idx_retraining_policies_due
    ON retraining_policies (next_run_at)
    WHERE enabled AND schedule_enabled AND deleted_at IS NULL;

CREATE TRIGGER trg_retraining_policies_updated_at
    BEFORE UPDATE ON retraining_policies
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

CREATE TABLE retraining_runs (
    id                     uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id           uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    capability_id          uuid NOT NULL REFERENCES ai_capabilities(id) ON DELETE CASCADE,
    policy_id              uuid REFERENCES retraining_policies(id) ON DELETE SET NULL,

    trigger                text NOT NULL
                           CHECK (trigger IN ('manual', 'schedule', 'drift')),
    status                 text NOT NULL DEFAULT 'pending'
                           CHECK (status IN ('pending', 'training', 'evaluating',
                                             'awaiting_approval', 'promoted',
                                             'rejected', 'failed', 'cancelled')),

    -- Lineage into the reused pipeline. Every id is null until its stage runs.
    feature_set_version_id uuid REFERENCES feature_set_versions(id) ON DELETE RESTRICT,
    training_job_id        uuid REFERENCES training_jobs(id) ON DELETE SET NULL,
    experiment_id          uuid REFERENCES experiments(id) ON DELETE SET NULL,
    model_id               uuid REFERENCES models(id) ON DELETE SET NULL,
    evaluation_job_id      uuid REFERENCES evaluation_jobs(id) ON DELETE SET NULL,

    -- The gate outcome, verbatim, so a rejection can be explained months later
    -- without re-running anything.
    acceptance_check       jsonb,
    -- Why the run ended where it did: the failing rule, the losing comparison
    -- against the active model, or the promotion budget being spent.
    reason                 text NOT NULL DEFAULT '',
    error                  text NOT NULL DEFAULT '',

    created_by             uuid REFERENCES users(id) ON DELETE SET NULL,
    approved_by            uuid REFERENCES users(id) ON DELETE SET NULL,
    created_at             timestamptz NOT NULL DEFAULT now(),
    updated_at             timestamptz NOT NULL DEFAULT now(),
    started_at             timestamptz,
    finished_at            timestamptz
);

CREATE INDEX idx_retraining_runs_capability
    ON retraining_runs (capability_id, created_at DESC);
CREATE INDEX idx_retraining_runs_workspace
    ON retraining_runs (workspace_id, created_at DESC);
-- Backs both the cooldown check and the rolling promotion budget.
CREATE INDEX idx_retraining_runs_status_created
    ON retraining_runs (capability_id, status, created_at DESC);

CREATE TRIGGER trg_retraining_runs_updated_at
    BEFORE UPDATE ON retraining_runs
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

COMMENT ON COLUMN retraining_runs.status IS
    'pending → training → evaluating → (promoted | awaiting_approval | rejected); failed on any pipeline error. rejected means the candidate lost the gate and the active version was left untouched.';

COMMIT;
