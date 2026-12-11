package finetune

import (
	"context"

	"github.com/google/uuid"
)

// Runner executes a fine-tune run for one path and reports the resulting model.
// Two implementations exist — self-hosted (Training Plane / GPU, weights to
// object storage) and provider (a provider fine-tune API polled to completion) —
// selected per job by its Path. Kept behind this seam so the service is offline-
// testable: a test wires a fake runner, main wires the real HTTP/provider ones.
type Runner interface {
	// Run performs the fine-tune. dataRef is the prepared training-data reference
	// (an object-storage key or a provider-side file id, per path). A non-nil
	// error fails the job; ctx cancellation signals the runner to stop.
	Run(ctx context.Context, job *Job, dataRef string) (Outcome, error)
}

// Outcome is what a Runner produces. For the self-hosted path the weights live at
// ArtifactKey and ResultModelIdentifier names the served model; for the provider
// path ResultModelIdentifier is the provider's fine-tuned model id and
// ProviderJobID is the backend's job handle (recorded as the portability caveat).
type Outcome struct {
	ProviderJobID         string
	ResultModelIdentifier string
	ArtifactKey           string
	CostUSD               float64
}

// DataSource resolves a dataset version into the training-data reference a Runner
// consumes, scoped to the workspace so a job cannot train on another workspace's
// data. Optional: when unwired the dataset version id itself is passed through as
// the reference (the runner resolves it).
type DataSource interface {
	TrainingRef(ctx context.Context, workspaceID, datasetVersionID uuid.UUID) (string, error)
}

// CapabilitySource resolves a capability's workspace so a job cannot target a
// capability outside the workspace it was submitted for — the structural tenant
// boundary the RAG module (P-143) also relies on. Optional.
type CapabilitySource interface {
	WorkspaceOf(ctx context.Context, capabilityID uuid.UUID) (uuid.UUID, error)
}

// CostGuard enforces and books the per-org fine-tune budget (P-145 pattern). Check
// hard-stops a run whose org budget is spent; Record books the finished job's
// cost. Optional: when unwired, budgets are not enforced (a control plane without
// budgeting still runs jobs).
type CostGuard interface {
	Check(ctx context.Context, orgID uuid.UUID) error
	Record(ctx context.Context, orgID uuid.UUID, costUSD float64)
}

// CandidateFactory turns a finished fine-tune into a pinnable registry entry: it
// creates a model adapter (P-140) for the resulting model and returns its id.
// This is the "candidate → registry" step. Promotion itself stays the existing
// generative flow (pin → evaluate → activate), so no new promotion path is
// introduced. Optional: when unwired, a finished job records its result model
// without materializing an adapter (the operator creates one by hand).
type CandidateFactory interface {
	CreateCandidate(ctx context.Context, in CandidateInput) (uuid.UUID, error)
}

// CandidateInput is the model adapter to create for a finished fine-tune.
type CandidateInput struct {
	OrgID           uuid.UUID
	Name            string
	Provider        string
	ModelIdentifier string
	// ArtifactKey is set for the self-hosted path (the served endpoint reads the
	// weights from object storage); empty for the provider path.
	ArtifactKey string
	CreatedBy   *uuid.UUID
}
