package retraining

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
)

// The retraining module orchestrates modules it must not depend on directly.
// Each collaborator is reduced to the narrowest interface the orchestration
// needs, implemented by an adapter in cmd/aiforge — the same pattern the
// training, deployment and monitoring modules already use for cross-module
// reads.

// ModelRef is the slice of the capability's active model that a retraining run
// needs to reproduce its training setup.
type ModelRef struct {
	ID                  uuid.UUID
	WorkspaceID         uuid.UUID
	Name                string
	Algorithm           string
	FeatureSetVersionID uuid.UUID
	ExperimentID        uuid.UUID
}

// ActiveModelSource resolves the model currently serving a capability.
// Retraining has nothing to retrain without one: the active model is what
// supplies the algorithm, the feature set lineage, and the name whose version
// the candidate increments.
type ActiveModelSource interface {
	ActiveModel(ctx context.Context, capabilityID uuid.UUID) (ModelRef, error)
}

// CapabilitySource reads the capability's acceptance criteria, which are both
// the promotion gate and the source of the metric used to compare a candidate
// against the active model.
type CapabilitySource interface {
	Get(ctx context.Context, id uuid.UUID) (*ai_capability.Capability, error)
}

// FeatureSetSource resolves the newest version of the feature set that the
// active model was trained on. Retraining always pins a concrete version
// (docs/17 "Version Alignment"); it picks the latest so a new dataset version
// materialized since the last training is actually used.
type FeatureSetSource interface {
	LatestVersionOf(ctx context.Context, featureSetVersionID uuid.UUID) (uuid.UUID, error)
}

// JobState is the terminal-or-not view of a submitted job, shared by the
// training and evaluation pollers.
type JobState struct {
	Done      bool
	Succeeded bool
	Error     string
}

// TrainingSource submits a training job and reports its state. Retraining
// reuses the training pipeline rather than running its own (docs/17).
type TrainingSource interface {
	Submit(ctx context.Context, workspaceID, featureSetVersionID uuid.UUID,
		algorithm string, hyperparams map[string]any, createdBy *uuid.UUID) (uuid.UUID, error)
	State(ctx context.Context, jobID uuid.UUID) (JobState, error)
}

// ExperimentSource reads the immutable record a training job produced.
type ExperimentSource interface {
	// Params returns the hyperparameters an experiment ran with, so a
	// retraining run reproduces the active model's configuration rather than
	// silently retraining with defaults.
	Params(ctx context.Context, experimentID uuid.UUID) (map[string]any, error)
	// ByJob returns the experiment id and artifact reference for a finished
	// training job.
	ByJob(ctx context.Context, jobID uuid.UUID) (experimentID uuid.UUID, artifactRef string, err error)
}

// EvaluationSource submits an evaluation and reads its report.
type EvaluationSource interface {
	Submit(ctx context.Context, workspaceID, modelID uuid.UUID, createdBy *uuid.UUID) (uuid.UUID, error)
	State(ctx context.Context, jobID uuid.UUID) (JobState, error)
	// Metrics returns the metrics of a model's latest succeeded evaluation
	// report, or a not-found domain error when it has none.
	Metrics(ctx context.Context, modelID uuid.UUID) (map[string]any, error)
}

// RegistrySource registers the candidate and, when it passes every gate,
// promotes it. Promotion reuses the P-050/P-052 acceptance gate — Publish
// itself refuses a model whose acceptance criteria fail, so auto-promotion
// cannot bypass the check even if this module's own gate were wrong.
type RegistrySource interface {
	RegisterCandidate(ctx context.Context, workspaceID, experimentID, featureSetVersionID uuid.UUID,
		name, algorithm, artifactRef string, createdBy *uuid.UUID) (uuid.UUID, error)
	AcceptanceCheck(ctx context.Context, modelID, capabilityID uuid.UUID) (*ai_capability.AcceptanceCheck, error)
	// Promote takes a candidate all the way to the capability's active version
	// (candidate → staging → production → activate).
	Promote(ctx context.Context, modelID, capabilityID uuid.UUID, createdBy *uuid.UUID) error
}

// DriftSource reads the latest drift signal for a capability (P-082). Returns
// ok=false when the capability has no deployment, or no drift run has scored it.
type DriftSource interface {
	LatestDatasetDriftScore(ctx context.Context, capabilityID uuid.UUID) (score float64, at time.Time, ok bool, err error)
}

// Notifier reports the outcome of an automatic action. docs/17: "Notify on
// Every Automatic Action" — silent automation erodes trust and hides
// regressions. The default implementation logs; a real channel is post-MVP.
type Notifier interface {
	RetrainingFinished(ctx context.Context, run *Run)
}
