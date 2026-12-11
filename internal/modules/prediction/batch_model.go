package prediction

import (
	"time"

	"github.com/google/uuid"
)

// BatchStatus is the lifecycle state of a batch prediction job
// (docs/15-prediction-service.md: Submitted → Queued → Running → Completed /
// Failed). "Submitted" is not a stored state: a job is persisted as queued the
// moment the request is accepted.
type BatchStatus string

const (
	BatchQueued    BatchStatus = "queued"
	BatchRunning   BatchStatus = "running"
	BatchSucceeded BatchStatus = "succeeded"
	BatchFailed    BatchStatus = "failed"
	BatchCancelled BatchStatus = "cancelled"
)

// Valid reports whether s is a known status.
func (s BatchStatus) Valid() bool {
	switch s {
	case BatchQueued, BatchRunning, BatchSucceeded, BatchFailed, BatchCancelled:
		return true
	}
	return false
}

// IsTerminal reports whether the status is a final state.
func (s BatchStatus) IsTerminal() bool {
	switch s {
	case BatchSucceeded, BatchFailed, BatchCancelled:
		return true
	}
	return false
}

// CanTransitionTo reports whether transitioning from s to next is allowed.
// Unlike training jobs, a failed batch job is not retryable in place — the
// input is still in storage, so resubmitting is both cheaper to reason about
// and keeps the reference_time freeze honest (a retry days later must not
// silently reuse the original job's frozen reference_time).
func (s BatchStatus) CanTransitionTo(next BatchStatus) bool {
	switch s {
	case BatchQueued:
		return next == BatchRunning || next == BatchCancelled || next == BatchFailed
	case BatchRunning:
		return next == BatchSucceeded || next == BatchFailed || next == BatchCancelled
	default:
		return false
	}
}

// Input formats accepted as a batch job's source. Inline `inputs` are staged as
// JSONL; an uploaded file referenced by key may be either.
const (
	FormatJSONL = "jsonl"
	FormatCSV   = "csv"
)

// BatchJob is one asynchronous scoring run over many records.
//
// DeploymentID, ArtifactRef, InputSchema and OutputSchema are snapshots taken
// when the job was submitted, not live lookups: a redeploy or contract edit
// while the job runs must not change what the remaining rows are scored
// against.
type BatchJob struct {
	ID           uuid.UUID `json:"id"`
	WorkspaceID  uuid.UUID `json:"workspace_id"`
	CapabilityID uuid.UUID `json:"capability_id"`
	DeploymentID uuid.UUID `json:"deployment_id"`

	// ArtifactRef and the two schemas are storage keys and internal contract
	// shapes; they are not part of the public job representation.
	ArtifactRef  string         `json:"-"`
	InputSchema  map[string]any `json:"-"`
	OutputSchema map[string]any `json:"-"`

	Status      BatchStatus `json:"status"`
	InputKey    string      `json:"-"`
	InputFormat string      `json:"input_format"`
	OutputKey   string      `json:"-"`

	// ReferenceTime is frozen at submit and passed to every chunk so derived
	// features (P-088) resolve identically for the first and last row.
	ReferenceTime time.Time `json:"reference_time"`

	TotalRows     int `json:"total_rows"`
	ProcessedRows int `json:"processed_rows"`
	FailedRows    int `json:"failed_rows"`

	Error      string     `json:"error,omitempty"`
	CreatedBy  *uuid.UUID `json:"created_by,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

// HasOutput reports whether a result file exists to download.
func (j *BatchJob) HasOutput() bool { return j.OutputKey != "" }

// SubmitBatchInput is the validated input for creating a batch job. Exactly one
// of Inputs or InputKey is set; the service rejects both or neither.
//
// InputKey is never taken from an API caller. The submit handler stages an
// uploaded file into the workspace's upload prefix and fills it in with the key
// it generated; Submit then re-validates that the key lies under that prefix.
// A caller-chosen key would let one workspace's job read another's objects out
// of the shared bucket.
type SubmitBatchInput struct {
	WorkspaceID  uuid.UUID
	CapabilityID uuid.UUID
	Inputs       []map[string]any
	InputKey     string
	CreatedBy    *uuid.UUID
}

// createBatchJob is the fully-resolved row the repository inserts, after the
// service has snapshotted the route and staged the input.
type createBatchJob struct {
	WorkspaceID   uuid.UUID
	CapabilityID  uuid.UUID
	DeploymentID  uuid.UUID
	ArtifactRef   string
	InputSchema   map[string]any
	OutputSchema  map[string]any
	InputKey      string
	InputFormat   string
	ReferenceTime time.Time
	TotalRows     int
	CreatedBy     *uuid.UUID
}

// BatchListParams controls pagination and optional filtering of job lists.
// WorkspaceID is required — batch jobs are always workspace-scoped.
type BatchListParams struct {
	WorkspaceID  uuid.UUID
	CapabilityID uuid.UUID // zero means all capabilities
	Status       BatchStatus
	Page         int
	PageSize     int
}

// Normalize applies defaults and clamps bounds.
func (p *BatchListParams) Normalize() {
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
func (p BatchListParams) Offset() int { return (p.Page - 1) * p.PageSize }

// DownloadLink is a time-limited URL to a job's result file.
type DownloadLink struct {
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expires_at"`
}
