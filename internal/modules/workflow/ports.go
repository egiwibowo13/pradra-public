package workflow

import (
	"context"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
)

// The workflow module orchestrates modules it must not depend on directly. Each
// collaborator is reduced to the narrowest interface the orchestration needs,
// implemented by an adapter in cmd/aiforge — the same pattern retraining,
// deployment and monitoring already use.

// CapabilitySource reads a capability's contract. Used at save time to check a
// capability step's mapped inputs satisfy the contract, and at run start to
// resolve output field names.
type CapabilitySource interface {
	Get(ctx context.Context, id uuid.UUID) (*ai_capability.Capability, error)
}

// DeploymentResolver reports a capability's active deployment. Returns ok=false
// when the capability has no running deployment. Retraining and drift both read
// capability↔deployment through a like adapter.
//
// It is called at run start to snapshot the serving deployment, and again when a
// capability step executes: if the deployment changed since start the run fails
// rather than silently scoring a different model version (the P-081/P-088
// snapshot lesson).
type DeploymentResolver interface {
	ActiveDeployment(ctx context.Context, capabilityID uuid.UUID) (DeploymentRef, bool, error)
}

// Predictor scores a capability step. The adapter wraps the same contract-
// validated prediction path the real-time endpoint uses (P-061/P-062), so a
// workflow prediction is validated, recorded to history, and metered exactly
// like a direct one. A MODEL_UNAVAILABLE or timeout is reported as retryable so
// the executor's per-step policy can retry it.
type Predictor interface {
	Predict(ctx context.Context, capabilityID uuid.UUID, inputs map[string]any) (outputs map[string]any, retryable bool, err error)
}

// ConnectorSource validates that an external-action step names a real connector
// in the workflow's workspace, at save time. The credential itself never leaves
// the connector module (P-085).
type ConnectorSource interface {
	Exists(ctx context.Context, connectorID, workspaceID uuid.UUID) (bool, error)
}

// ExternalActionExecutor performs an external-action step through a connector.
// The idempotency key is stable across retries of one step, so a connector that
// already applied the side effect for that key does not apply it again. Only an
// action declared idempotent is retried by the executor; retryable reports
// whether the connector considers this failure worth retrying at all.
type ExternalActionExecutor interface {
	Execute(ctx context.Context, connectorID uuid.UUID, inputs map[string]any, idempotencyKey string) (output map[string]any, retryable bool, err error)
}

// Notifier reports a run's terminal outcome. docs/future/02: production-affecting
// automation must be observable. The default implementation logs.
type Notifier interface {
	WorkflowRunFinished(ctx context.Context, run *Run)
}
