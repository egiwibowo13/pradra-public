package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	"github.com/aiforge/aiforge/internal/modules/capability_binding"
	"github.com/aiforge/aiforge/internal/modules/deployment"
	"github.com/aiforge/aiforge/internal/modules/evaluation"
	"github.com/aiforge/aiforge/internal/modules/experiment"
	"github.com/aiforge/aiforge/internal/modules/feature_engineering"
	"github.com/aiforge/aiforge/internal/modules/model_registry"
	"github.com/aiforge/aiforge/internal/modules/monitoring"
	"github.com/aiforge/aiforge/internal/modules/retraining"
	"github.com/aiforge/aiforge/internal/modules/training"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Adapters that let the retraining module (P-083) orchestrate the training,
// experiment, evaluation and registry modules without importing them. Each one
// implements the narrowest interface the orchestration needs, mirroring the
// pattern already used for training's VersionResolver and monitoring's drift
// sources.

// retrainActiveModelSource resolves the model currently bound to a capability.
type retrainActiveModelSource struct {
	bindings *capability_binding.Service
	models   *model_registry.Service
}

func (a *retrainActiveModelSource) ActiveModel(ctx context.Context, capabilityID uuid.UUID) (retraining.ModelRef, error) {
	binding, err := a.bindings.GetActive(ctx, capabilityID)
	if err != nil {
		return retraining.ModelRef{}, err
	}
	m, err := a.models.Get(ctx, binding.ModelVersionID)
	if err != nil {
		return retraining.ModelRef{}, err
	}
	return retraining.ModelRef{
		ID:                  m.ID,
		WorkspaceID:         m.WorkspaceID,
		Name:                m.Name,
		Algorithm:           m.Algorithm,
		FeatureSetVersionID: m.FeatureSetVersionID,
		ExperimentID:        m.ExperimentID,
	}, nil
}

// retrainFeatureSetSource resolves the newest version of the feature set the
// active model was trained on, so a dataset refreshed since then is used.
type retrainFeatureSetSource struct {
	fe *feature_engineering.Service
}

func (a *retrainFeatureSetSource) LatestVersionOf(ctx context.Context, featureSetVersionID uuid.UUID) (uuid.UUID, error) {
	current, err := a.fe.GetVersion(ctx, featureSetVersionID)
	if err != nil {
		return uuid.UUID{}, err
	}
	// ListVersions is ordered version_number DESC, so page 1 of size 1 is the
	// newest version of that feature set.
	versions, _, err := a.fe.ListVersions(ctx, feature_engineering.FeatureSetVersionListParams{
		FeatureSetID: current.FeatureSetID, Page: 1, PageSize: 1,
	})
	if err != nil {
		return uuid.UUID{}, err
	}
	if len(versions) == 0 {
		// Can't happen while `current` exists, but returning the current
		// version is the safe reading of "latest" rather than a zero UUID.
		return current.ID, nil
	}
	return versions[0].ID, nil
}

// retrainTrainingSource submits training jobs through the existing pipeline.
type retrainTrainingSource struct {
	train *training.Service
}

func (a *retrainTrainingSource) Submit(ctx context.Context, workspaceID, fsvID uuid.UUID,
	algorithm string, hyperparams map[string]any, createdBy *uuid.UUID) (uuid.UUID, error) {
	job, err := a.train.Submit(ctx, training.SubmitInput{
		WorkspaceID:         workspaceID,
		FeatureSetVersionID: fsvID,
		Algorithm:           algorithm,
		Hyperparams:         hyperparams,
		MaxAttempts:         1,
		CreatedBy:           createdBy,
	})
	if err != nil {
		// Submit returns the job alongside a non-fatal publish error: the job
		// is queued and a startup reaper re-dispatches it. Treat that as
		// success — the run's poller will pick the job up either way.
		if job == nil {
			return uuid.UUID{}, err
		}
	}
	return job.ID, nil
}

func (a *retrainTrainingSource) State(ctx context.Context, jobID uuid.UUID) (retraining.JobState, error) {
	job, err := a.train.Get(ctx, jobID)
	if err != nil {
		return retraining.JobState{}, err
	}
	return retraining.JobState{
		Done:      job.Status.IsTerminal(),
		Succeeded: job.Status == training.StatusSucceeded,
		Error:     job.Error,
	}, nil
}

// retrainExperimentSource reads the immutable record a training job produced.
type retrainExperimentSource struct {
	exps *experiment.Service
}

func (a *retrainExperimentSource) Params(ctx context.Context, experimentID uuid.UUID) (map[string]any, error) {
	e, err := a.exps.Get(ctx, experimentID)
	if err != nil {
		return nil, err
	}
	if e.Params == nil {
		return map[string]any{}, nil
	}
	return e.Params, nil
}

func (a *retrainExperimentSource) ByJob(ctx context.Context, jobID uuid.UUID) (uuid.UUID, string, error) {
	e, err := a.exps.GetByJobID(ctx, jobID)
	if err != nil {
		return uuid.UUID{}, "", err
	}
	if e.ArtifactRef == "" {
		return uuid.UUID{}, "", domerr.New(domerr.CodeInternal,
			"training job produced no model artifact")
	}
	return e.ID, e.ArtifactRef, nil
}

// retrainEvaluationSource runs the P-050 evaluation over the candidate.
type retrainEvaluationSource struct {
	evals *evaluation.Service
}

func (a *retrainEvaluationSource) Submit(ctx context.Context, workspaceID, modelID uuid.UUID, createdBy *uuid.UUID) (uuid.UUID, error) {
	job, err := a.evals.Submit(ctx, evaluation.SubmitInput{
		WorkspaceID: workspaceID, ModelID: modelID, CreatedBy: createdBy,
	})
	if err != nil {
		return uuid.UUID{}, err
	}
	return job.ID, nil
}

func (a *retrainEvaluationSource) State(ctx context.Context, jobID uuid.UUID) (retraining.JobState, error) {
	job, err := a.evals.Get(ctx, jobID)
	if err != nil {
		return retraining.JobState{}, err
	}
	return retraining.JobState{
		Done:      job.Status.IsTerminal(),
		Succeeded: job.Status == evaluation.StatusSucceeded,
		Error:     job.Error,
	}, nil
}

// Metrics returns the metrics of a model's latest succeeded evaluation report.
// A model with no succeeded evaluation yields the NOT_FOUND domain error the
// retraining gate expects — that is how "the active model was never evaluated"
// is distinguished from "the report has no such metric".
func (a *retrainEvaluationSource) Metrics(ctx context.Context, modelID uuid.UUID) (map[string]any, error) {
	report, err := a.evals.LatestSucceededReport(ctx, modelID)
	if err != nil {
		return nil, err
	}
	metrics, _ := report["metrics"].(map[string]any)
	if metrics == nil {
		metrics = map[string]any{}
	}
	return metrics, nil
}

// retrainRegistrySource registers the candidate and promotes it.
type retrainRegistrySource struct {
	models *model_registry.Service
}

func (a *retrainRegistrySource) RegisterCandidate(ctx context.Context, workspaceID, experimentID, fsvID uuid.UUID,
	name, algorithm, artifactRef string, createdBy *uuid.UUID) (uuid.UUID, error) {
	m, err := a.models.RegisterCandidate(ctx, model_registry.RegisterCandidateInput{
		WorkspaceID:         workspaceID,
		Name:                name, // version auto-increments per (workspace, name)
		ExperimentID:        experimentID,
		FeatureSetVersionID: fsvID,
		Algorithm:           algorithm,
		ArtifactRef:         artifactRef,
		CreatedBy:           createdBy,
	})
	if err != nil {
		return uuid.UUID{}, err
	}
	return m.ID, nil
}

func (a *retrainRegistrySource) AcceptanceCheck(ctx context.Context, modelID, capabilityID uuid.UUID) (*ai_capability.AcceptanceCheck, error) {
	return a.models.AcceptanceCheck(ctx, modelID, capabilityID)
}

// Promote walks the candidate up the stage ladder and makes it active. Publish
// re-runs the acceptance gate on the first hop, so a candidate that should not
// ship cannot be promoted even if the retraining module's own gate were wrong
// — the gate is enforced where promotion happens, not only where it is decided.
func (a *retrainRegistrySource) Promote(ctx context.Context, modelID, capabilityID uuid.UUID, createdBy *uuid.UUID) error {
	// candidate → staging
	if _, err := a.models.Publish(ctx, modelID, &capabilityID, createdBy); err != nil {
		return err
	}
	// staging → production
	if _, err := a.models.Publish(ctx, modelID, &capabilityID, createdBy); err != nil {
		return err
	}
	_, err := a.models.Activate(ctx, modelID, capabilityID, createdBy)
	return err
}

// retrainDriftSource reads the P-082 drift signal for a capability, by way of
// the production deployment that serves it — drift is scored per deployment,
// while a retraining policy is attached to the capability.
type retrainDriftSource struct {
	deployments *deployment.Service
	drift       *monitoring.DriftService
}

func (a *retrainDriftSource) LatestDatasetDriftScore(ctx context.Context, capabilityID uuid.UUID) (float64, time.Time, bool, error) {
	deps, _, err := a.deployments.List(ctx, deployment.ListParams{
		CapabilityID: capabilityID, Environment: deployment.EnvProduction, PageSize: 1,
	})
	if err != nil {
		return 0, time.Time{}, false, err
	}
	if len(deps) == 0 {
		return 0, time.Time{}, false, nil // capability is not deployed: nothing to drift
	}

	run, err := a.drift.LatestRun(ctx, deps[0].ID)
	if err != nil {
		if de := domerr.As(err); de != nil && de.Code == domerr.CodeNotFound {
			return 0, time.Time{}, false, nil // never evaluated
		}
		return 0, time.Time{}, false, err
	}
	// Only a succeeded run carries a score. A skipped run means the deployment
	// had too little traffic to compare, which is not evidence of no drift and
	// must never be read as a 0.
	if run.Status != monitoring.RunSucceeded {
		return 0, time.Time{}, false, nil
	}
	return run.DatasetDriftScore, run.CreatedAt, true, nil
}

// retrainLogNotifier reports every automatic outcome to the log. docs/17 wants
// the capability owner notified on every automatic action; a real channel
// (email/chat) is post-MVP, and logging is the honest MVP of that.
type retrainLogNotifier struct {
	log *slog.Logger
}

func (n retrainLogNotifier) RetrainingFinished(_ context.Context, run *retraining.Run) {
	level := slog.LevelInfo
	if run.Status == retraining.StatusFailed {
		level = slog.LevelError
	}
	n.log.Log(context.Background(), level, "retraining: run finished",
		"run_id", run.ID,
		"capability_id", run.CapabilityID,
		"trigger", run.Trigger,
		"status", run.Status,
		"model_id", run.ModelID,
		"reason", run.Reason,
		"error", run.Error)
}
