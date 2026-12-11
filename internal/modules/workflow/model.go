package workflow

import (
	"time"

	"github.com/google/uuid"
)

// WorkflowStatus is a workflow's operational state. A disabled workflow still
// accepts a manual run (the retraining-policy rule: turning automation off must
// not remove the button); an archived one refuses every trigger.
type WorkflowStatus string

const (
	WorkflowActive   WorkflowStatus = "active"
	WorkflowDisabled WorkflowStatus = "disabled"
	WorkflowArchived WorkflowStatus = "archived"
)

// ValidationStatus is whether a saved version is runnable.
type ValidationStatus string

const (
	Valid   ValidationStatus = "valid"
	Invalid ValidationStatus = "invalid"
)

// Workflow is a business process composed of capability steps in a workspace.
type Workflow struct {
	ID          uuid.UUID      `json:"id"`
	WorkspaceID uuid.UUID      `json:"workspace_id"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Status      WorkflowStatus `json:"status"`

	CurrentVersionID *uuid.UUID `json:"current_version_id,omitempty"`

	ScheduleEnabled         bool       `json:"schedule_enabled"`
	ScheduleIntervalSeconds *int64     `json:"schedule_interval_seconds,omitempty"`
	NextRunAt               *time.Time `json:"next_run_at,omitempty"`
	LastRunAt               *time.Time `json:"last_run_at,omitempty"`

	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	UpdatedBy *uuid.UUID `json:"updated_by,omitempty"`

	// CurrentVersion is populated on a detail read; nil in a list.
	CurrentVersion *Version `json:"current_version,omitempty"`
}

// ScheduleInterval returns the schedule interval as a duration and whether one
// is configured.
func (w Workflow) ScheduleInterval() (time.Duration, bool) {
	if w.ScheduleIntervalSeconds == nil || *w.ScheduleIntervalSeconds <= 0 {
		return 0, false
	}
	return time.Duration(*w.ScheduleIntervalSeconds) * time.Second, true
}

// Version is an immutable saved definition of a workflow.
type Version struct {
	ID               uuid.UUID         `json:"id"`
	WorkflowID       uuid.UUID         `json:"workflow_id"`
	Version          int               `json:"version"`
	Definition       Definition        `json:"definition"`
	ValidationStatus ValidationStatus  `json:"validation_status"`
	ValidationErrors []ValidationIssue `json:"validation_errors,omitempty"`
	CreatedAt        time.Time         `json:"created_at"`
	CreatedBy        *uuid.UUID        `json:"created_by,omitempty"`
}

// ValidationIssue is one save-time problem with a definition, addressed to the
// offending step or field so an editor can point at it.
type ValidationIssue struct {
	Step  string `json:"step,omitempty"`
	Field string `json:"field,omitempty"`
	Issue string `json:"issue"`
}

// RunTrigger is what started a run.
type RunTrigger string

const (
	RunTriggerAPI      RunTrigger = "api"
	RunTriggerSchedule RunTrigger = "schedule"
	RunTriggerEvent    RunTrigger = "event"
)

func (t RunTrigger) valid() bool {
	switch t {
	case RunTriggerAPI, RunTriggerSchedule, RunTriggerEvent:
		return true
	}
	return false
}

// RunStatus is where a run sits.
type RunStatus string

const (
	RunQueued           RunStatus = "queued"
	RunRunning          RunStatus = "running"
	RunAwaitingApproval RunStatus = "awaiting_approval"
	RunSucceeded        RunStatus = "succeeded"
	RunFailed           RunStatus = "failed"
	RunExpired          RunStatus = "expired"
	RunCancelled        RunStatus = "cancelled"
)

// IsTerminal reports whether the status is final.
func (s RunStatus) IsTerminal() bool {
	switch s {
	case RunSucceeded, RunFailed, RunExpired, RunCancelled:
		return true
	}
	return false
}

// Run is one orchestration of a workflow version.
type Run struct {
	ID                uuid.UUID  `json:"id"`
	WorkflowID        uuid.UUID  `json:"workflow_id"`
	WorkflowVersionID uuid.UUID  `json:"workflow_version_id"`
	WorkspaceID       uuid.UUID  `json:"workspace_id"`
	Trigger           RunTrigger `json:"trigger"`
	Status            RunStatus  `json:"status"`

	Input          map[string]any `json:"input"`
	Snapshot       Snapshot       `json:"snapshot"`
	Outputs        map[string]any `json:"outputs,omitempty"`
	CurrentStepKey string         `json:"current_step_key,omitempty"`
	Error          string         `json:"error,omitempty"`

	CreatedBy  *uuid.UUID `json:"created_by,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`

	// Steps is populated on a detail read.
	Steps []*StepRun `json:"steps,omitempty"`
}

// Snapshot is the version definition and per-capability deployment frozen at
// run start.
type Snapshot struct {
	Definition  Definition               `json:"definition"`
	Deployments map[string]DeploymentRef `json:"deployments,omitempty"` // capability_id -> ref
}

// DeploymentRef is the slice of an active deployment a capability step needs to
// score against exactly the model version live when the run started.
type DeploymentRef struct {
	DeploymentID uuid.UUID `json:"deployment_id"`
	ArtifactRef  string    `json:"artifact_ref"`
}

// StepStatus is where a step run sits.
type StepStatus string

const (
	StepPending          StepStatus = "pending"
	StepRunning          StepStatus = "running"
	StepSucceeded        StepStatus = "succeeded"
	StepFailed           StepStatus = "failed"
	StepAwaitingApproval StepStatus = "awaiting_approval"
	StepExpired          StepStatus = "expired"
	StepSkipped          StepStatus = "skipped"
	StepCancelled        StepStatus = "cancelled"
)

// StepRun is one step of a run.
type StepRun struct {
	ID       uuid.UUID      `json:"id"`
	RunID    uuid.UUID      `json:"run_id"`
	StepKey  string         `json:"step_key"`
	StepType StepType       `json:"step_type"`
	Status   StepStatus     `json:"status"`
	Input    map[string]any `json:"input,omitempty"`
	Output   map[string]any `json:"output,omitempty"`
	Attempt  int            `json:"attempt"`
	// IdempotencyKey is stable across retries of this step.
	IdempotencyKey string     `json:"idempotency_key"`
	Error          string     `json:"error,omitempty"`
	ExpiresAt      *time.Time `json:"expires_at,omitempty"`
	ApprovedBy     *uuid.UUID `json:"approved_by,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
	StartedAt      *time.Time `json:"started_at,omitempty"`
	FinishedAt     *time.Time `json:"finished_at,omitempty"`
}

// RunListParams paginates a workflow's run history.
type RunListParams struct {
	WorkflowID uuid.UUID
	Status     RunStatus
	Page       int
	PageSize   int
}

// Normalize applies defaults and clamps bounds.
func (p *RunListParams) Normalize() {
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
func (p RunListParams) Offset() int { return (p.Page - 1) * p.PageSize }

// UpsertInput is the validated input for creating or updating a workflow. On
// create WorkflowID is zero; on update it names the workflow whose definition is
// replaced with a new version.
type UpsertInput struct {
	WorkspaceID             uuid.UUID
	Name                    string
	Description             string
	Definition              Definition
	ScheduleEnabled         bool
	ScheduleIntervalSeconds *int64
	UpdatedBy               *uuid.UUID
}
