-- Drift detection (P-082). Two tables:
--
-- drift_baselines — the frozen training-time distribution a deployment's model
-- is compared against. One row per model: the model's feature set version
-- pins exactly one immutable dataset version, so the baseline can never
-- legitimately differ between two runs of the same model. Built on first use
-- and reused thereafter (dataset versions are immutable and never hard-deleted,
-- so a lazily-built baseline is identical to one built at training time).
--
-- drift_runs — one drift evaluation of one deployment over one time window.
-- Append-only history: a run is the evidence behind an alert, so it is kept
-- even after the deployment it observed is gone. Like prediction_history it
-- therefore carries deployment_id/model_id as plain indexed columns without
-- foreign keys.
--
-- Scores are PSI (Population Stability Index) against the baseline bins.
-- dataset_drift_score is the MAX of the per-feature scores, not the mean:
-- averaging over many stable features hides one feature that has collapsed,
-- which is exactly the case the alert exists to catch (docs/16).
BEGIN;

CREATE TABLE drift_baselines (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id       uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    model_id           uuid NOT NULL REFERENCES models(id) ON DELETE CASCADE,
    dataset_version_id uuid NOT NULL REFERENCES dataset_versions(id) ON DELETE RESTRICT,
    row_count          bigint NOT NULL DEFAULT 0,
    features           jsonb NOT NULL DEFAULT '[]'::jsonb,
    target             jsonb,
    created_at         timestamptz NOT NULL DEFAULT now(),
    UNIQUE (model_id)
);

CREATE INDEX idx_drift_baselines_workspace
    ON drift_baselines (workspace_id);

COMMENT ON COLUMN drift_baselines.features IS
    'Per-column baseline bins over the raw dataset version CSV, restricted to the columns the capability contract declares as inputs.';
COMMENT ON COLUMN drift_baselines.target IS
    'Baseline bins of the target column, compared against the live prediction distribution to detect model drift. Null when the feature set declares no target.';

CREATE TABLE drift_runs (
    id                     uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id           uuid NOT NULL,
    deployment_id          uuid NOT NULL,
    model_id               uuid NOT NULL,
    status                 text NOT NULL
                           CHECK (status IN ('succeeded', 'skipped', 'failed')),
    window_start           timestamptz NOT NULL,
    window_end             timestamptz NOT NULL,
    sample_count           integer NOT NULL DEFAULT 0,
    dataset_drift_score    double precision NOT NULL DEFAULT 0,
    prediction_drift_score double precision,
    severity               text NOT NULL DEFAULT 'low'
                           CHECK (severity IN ('low', 'medium', 'high')),
    features               jsonb NOT NULL DEFAULT '[]'::jsonb,
    error                  text NOT NULL DEFAULT '',
    created_at             timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_drift_runs_deployment
    ON drift_runs (deployment_id, created_at DESC);
CREATE INDEX idx_drift_runs_created
    ON drift_runs (created_at);

COMMENT ON COLUMN drift_runs.status IS
    'succeeded = scores computed; skipped = too few live samples in the window to compare; failed = baseline or history could not be read.';

COMMIT;
