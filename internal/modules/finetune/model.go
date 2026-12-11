// Package finetune implements LLM fine-tuning (P-144). Two paths share one
// lifecycle: a self-hosted path (LoRA/QLoRA on the Training Plane, weights the
// platform owns, artifact in object storage) and a provider path (submit to a
// provider fine-tune API, the artifact is the provider's model id).
//
// The module owns no promotion path of its own. A finished job produces a
// candidate model adapter (P-140); the operator pins it, evaluates it against
// the capability's golden set (P-142), and activates it through the EXISTING
// generative flow — so a fine-tuned model clears the same acceptance gate
// (P-051) a hand-built one does. Rollback is a re-pin (a pointer switch), never
// a re-fine-tune.
//
// Two controls guard the start of a run: a per-org, per-provider consent gate
// (provider path only — training data must not leave the platform without an
// explicit, recorded grant) and a per-org budget check (P-145 pattern).
//
// See docs/future/05-generative-ai.md and plans/P-144-llm-fine-tuning.md.
package finetune

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Path is which of the two fine-tuning routes a job takes.
type Path string

const (
	// PathSelfHosted trains open weights on the Training Plane; the artifact is
	// adapter weights in object storage. No provider consent is required — the
	// data never leaves the platform.
	PathSelfHosted Path = "selfhosted"
	// PathProvider submits to a provider fine-tune API; the artifact is the
	// provider's model id. Uploading data to the provider requires org consent.
	PathProvider Path = "provider"
)

// Valid reports whether p is a known path.
func (p Path) Valid() bool { return p == PathSelfHosted || p == PathProvider }

// Status is the lifecycle state of a fine-tune job. It mirrors the training
// job's states (P-040) so the two lifecycles read the same.
type Status string

const (
	StatusPending   Status = "pending"
	StatusRunning   Status = "running"
	StatusSucceeded Status = "succeeded"
	StatusFailed    Status = "failed"
	StatusCancelled Status = "cancelled"
)

// Valid reports whether s is a known status.
func (s Status) Valid() bool {
	switch s {
	case StatusPending, StatusRunning, StatusSucceeded, StatusFailed, StatusCancelled:
		return true
	}
	return false
}

// IsTerminal reports whether the status is a final state.
func (s Status) IsTerminal() bool {
	switch s {
	case StatusSucceeded, StatusFailed, StatusCancelled:
		return true
	}
	return false
}

// Consent is a recorded per-org, per-provider grant to upload training data to a
// closed provider — the license-acceptance analogue for data egress.
type Consent struct {
	ID        uuid.UUID  `json:"id"`
	OrgID     uuid.UUID  `json:"org_id"`
	Provider  string     `json:"provider"`
	Note      string     `json:"note,omitempty"`
	GrantedBy *uuid.UUID `json:"granted_by,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// Job is one fine-tune run and its immutable experiment record: the dataset
// version, hyperparameters, provider job id, cost, and resulting model.
type Job struct {
	ID           uuid.UUID `json:"id"`
	OrgID        uuid.UUID `json:"org_id"`
	WorkspaceID  uuid.UUID `json:"workspace_id"`
	CapabilityID uuid.UUID `json:"capability_id"`

	Path                Path           `json:"path"`
	Provider            string         `json:"provider"`
	BaseModelIdentifier string         `json:"base_model_identifier"`
	DatasetVersionID    uuid.UUID      `json:"dataset_version_id"`
	Hyperparams         map[string]any `json:"hyperparams"`

	Status                Status     `json:"status"`
	ProviderJobID         string     `json:"provider_job_id,omitempty"`
	ResultModelIdentifier string     `json:"result_model_identifier,omitempty"`
	ArtifactKey           string     `json:"artifact_key,omitempty"`
	CandidateAdapterID    *uuid.UUID `json:"candidate_adapter_id,omitempty"`
	CostUSD               float64    `json:"cost_usd"`
	Error                 string     `json:"error,omitempty"`

	CreatedBy  *uuid.UUID `json:"created_by,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

// SubmitInput is the validated request to start a fine-tune run.
type SubmitInput struct {
	OrgID               uuid.UUID
	WorkspaceID         uuid.UUID
	CapabilityID        uuid.UUID
	Path                Path
	Provider            string
	BaseModelIdentifier string
	DatasetVersionID    uuid.UUID
	Hyperparams         map[string]any
	CreatedBy           *uuid.UUID
}

// Normalize trims strings and defaults the hyperparameters.
func (in *SubmitInput) Normalize() {
	in.Provider = strings.TrimSpace(in.Provider)
	in.BaseModelIdentifier = strings.TrimSpace(in.BaseModelIdentifier)
	if in.Hyperparams == nil {
		in.Hyperparams = map[string]any{}
	}
}

// Validate checks required fields. The provider is validated against the
// self-hosted path (which is always its own provider) and, for the provider
// path, must be a non-empty closed-provider name — the consent/adapter layers
// reject an unknown one.
func (in SubmitInput) Validate() error {
	if in.OrgID == (uuid.UUID{}) {
		return fmt.Errorf("org_id is required")
	}
	if in.WorkspaceID == (uuid.UUID{}) {
		return fmt.Errorf("workspace_id is required")
	}
	if in.CapabilityID == (uuid.UUID{}) {
		return fmt.Errorf("capability_id is required")
	}
	if !in.Path.Valid() {
		return fmt.Errorf("path must be 'selfhosted' or 'provider'")
	}
	if in.BaseModelIdentifier == "" {
		return fmt.Errorf("base_model_identifier is required: pin an exact base model, not \"latest\"")
	}
	if in.DatasetVersionID == (uuid.UUID{}) {
		return fmt.Errorf("dataset_version_id is required")
	}
	switch in.Path {
	case PathSelfHosted:
		if in.Provider != "" && in.Provider != string(PathSelfHosted) {
			return fmt.Errorf("a self-hosted fine-tune's provider must be empty or 'selfhosted'")
		}
	case PathProvider:
		if in.Provider == "" {
			return fmt.Errorf("provider is required for a provider-path fine-tune")
		}
		if in.Provider == string(PathSelfHosted) {
			return fmt.Errorf("a provider-path fine-tune cannot use the self-hosted provider")
		}
	}
	if _, err := json.Marshal(in.Hyperparams); err != nil {
		return fmt.Errorf("invalid hyperparams: %w", err)
	}
	return nil
}

// providerValue returns the provider string stored on the job: the given
// provider for the provider path, and the self-hosted sentinel otherwise.
func (in SubmitInput) providerValue() string {
	if in.Path == PathSelfHosted {
		return string(PathSelfHosted)
	}
	return in.Provider
}

// ListParams paginates a capability's fine-tune jobs.
type ListParams struct {
	CapabilityID uuid.UUID
	Page         int
	PageSize     int
	Status       Status // empty means all
}

// Normalize applies defaults and clamps bounds.
func (p *ListParams) Normalize() {
	if p.Page < 1 {
		p.Page = 1
	}
	if p.PageSize < 1 {
		p.PageSize = 20
	}
	if p.PageSize > 100 {
		p.PageSize = 100
	}
}

// Offset returns the SQL offset for the normalized page.
func (p ListParams) Offset() int { return (p.Page - 1) * p.PageSize }
