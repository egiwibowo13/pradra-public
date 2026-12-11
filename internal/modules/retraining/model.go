package retraining

import (
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
)

// Trigger is what caused a retraining run (docs/17 "Rule Sources").
type Trigger string

const (
	TriggerManual   Trigger = "manual"
	TriggerSchedule Trigger = "schedule"
	TriggerDrift    Trigger = "drift"
)

// Valid reports whether t is a known trigger.
func (t Trigger) Valid() bool {
	switch t {
	case TriggerManual, TriggerSchedule, TriggerDrift:
		return true
	}
	return false
}

// Status is where a retraining run sits in the pipeline. The pipeline is the
// same one a hand-driven training takes — train → register candidate →
// evaluate → acceptance gate → promote. Retraining adds triggers and
// orchestration, not a second pipeline (docs/17).
type Status string

const (
	// StatusPending: the run row exists, nothing has been submitted yet.
	StatusPending Status = "pending"
	// StatusTraining: a training job was submitted and is queued or running.
	StatusTraining Status = "training"
	// StatusEvaluating: the candidate model exists and its evaluation runs.
	StatusEvaluating Status = "evaluating"
	// StatusAwaitingApproval: the candidate passed the gate, but the policy
	// requires an owner to press the button before production changes.
	StatusAwaitingApproval Status = "awaiting_approval"
	// StatusPromoted: the candidate is now the capability's active version.
	StatusPromoted Status = "promoted"
	// StatusRejected: the candidate lost the gate — acceptance criteria, the
	// comparison against the active model, or the promotion budget. The active
	// version is untouched. A rejection is the safety controls working, not an
	// error, which is why it is not `failed`.
	StatusRejected Status = "rejected"
	// StatusFailed: a stage of the pipeline errored.
	StatusFailed Status = "failed"
	// StatusCancelled: the run was cancelled before it finished.
	StatusCancelled Status = "cancelled"
)

// Valid reports whether s is a known status.
func (s Status) Valid() bool {
	switch s {
	case StatusPending, StatusTraining, StatusEvaluating, StatusAwaitingApproval,
		StatusPromoted, StatusRejected, StatusFailed, StatusCancelled:
		return true
	}
	return false
}

// IsTerminal reports whether the status is a final state.
func (s Status) IsTerminal() bool {
	switch s {
	case StatusPromoted, StatusRejected, StatusFailed, StatusCancelled:
		return true
	}
	return false
}

// ApprovalMode decides what happens to a candidate that passed the gate
// (docs/17 "Approval Modes").
type ApprovalMode string

const (
	// ApprovalAutomatic promotes a passing candidate without a human.
	ApprovalAutomatic ApprovalMode = "automatic"
	// ApprovalRequired parks a passing candidate in awaiting_approval. It is
	// the default: docs/17 says start manual and automate gradually, and
	// silent automation of production hides regressions.
	ApprovalRequired ApprovalMode = "approval_required"
)

// Valid reports whether m is a known approval mode.
func (m ApprovalMode) Valid() bool {
	return m == ApprovalAutomatic || m == ApprovalRequired
}

// Policy is a capability's retraining strategy plus its safety controls.
//
// Durations are seconds in both the JSON and the Go struct; the repository
// converts them to and from Postgres `interval`. A time.Duration field would
// marshal as nanoseconds, which is not an API.
type Policy struct {
	ID           uuid.UUID `json:"id"`
	WorkspaceID  uuid.UUID `json:"workspace_id"`
	CapabilityID uuid.UUID `json:"capability_id"`

	// Enabled arms the automatic triggers. A disabled policy still accepts a
	// manual trigger — turning automation off must not remove the button.
	Enabled bool `json:"enabled"`

	ScheduleEnabled         bool       `json:"schedule_enabled"`
	ScheduleIntervalSeconds *int64     `json:"schedule_interval_seconds,omitempty"`
	NextRunAt               *time.Time `json:"next_run_at,omitempty"`

	DriftEnabled   bool    `json:"drift_enabled"`
	DriftThreshold float64 `json:"drift_threshold"`

	// MinIntervalSeconds is the cooldown between runs of any trigger. The most
	// important safety control: without it a noisy drift signal retrains in a
	// loop (docs/17 "Use Cooldowns").
	MinIntervalSeconds int64 `json:"min_interval_seconds"`

	// MaxAutoPromotions caps automatic promotions in a rolling 24h window. A
	// human approval is not counted against it.
	MaxAutoPromotions int          `json:"max_auto_promotions"`
	ApprovalMode      ApprovalMode `json:"approval_mode"`

	LastRunAt *time.Time `json:"last_run_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	UpdatedBy *uuid.UUID `json:"updated_by,omitempty"`
}

// MinInterval returns the cooldown as a duration.
func (p Policy) MinInterval() time.Duration {
	return time.Duration(p.MinIntervalSeconds) * time.Second
}

// ScheduleInterval returns the schedule interval as a duration, and whether one
// is configured.
func (p Policy) ScheduleInterval() (time.Duration, bool) {
	if p.ScheduleIntervalSeconds == nil || *p.ScheduleIntervalSeconds <= 0 {
		return 0, false
	}
	return time.Duration(*p.ScheduleIntervalSeconds) * time.Second, true
}

// Run is one orchestration of the retraining pipeline for one capability.
type Run struct {
	ID           uuid.UUID  `json:"id"`
	WorkspaceID  uuid.UUID  `json:"workspace_id"`
	CapabilityID uuid.UUID  `json:"capability_id"`
	PolicyID     *uuid.UUID `json:"policy_id,omitempty"`

	Trigger Trigger `json:"trigger"`
	Status  Status  `json:"status"`

	// Lineage into the reused pipeline; each id is nil until its stage runs.
	FeatureSetVersionID *uuid.UUID `json:"feature_set_version_id,omitempty"`
	TrainingJobID       *uuid.UUID `json:"training_job_id,omitempty"`
	ExperimentID        *uuid.UUID `json:"experiment_id,omitempty"`
	ModelID             *uuid.UUID `json:"model_id,omitempty"`
	EvaluationJobID     *uuid.UUID `json:"evaluation_job_id,omitempty"`

	AcceptanceCheck *ai_capability.AcceptanceCheck `json:"acceptance_check,omitempty"`
	Reason          string                         `json:"reason,omitempty"`
	Error           string                         `json:"error,omitempty"`

	CreatedBy  *uuid.UUID `json:"created_by,omitempty"`
	ApprovedBy *uuid.UUID `json:"approved_by,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

// UpsertPolicyInput is the validated input for creating or replacing a policy.
type UpsertPolicyInput struct {
	WorkspaceID             uuid.UUID
	CapabilityID            uuid.UUID
	Enabled                 bool
	ScheduleEnabled         bool
	ScheduleIntervalSeconds *int64
	DriftEnabled            bool
	DriftThreshold          float64
	MinIntervalSeconds      int64
	// MaxAutoPromotions is a pointer so an explicit 0 — "never auto-promote" —
	// is distinguishable from "omitted, use the default". Read as a plain int it
	// would be silently rebuilt into the default by Normalize.
	MaxAutoPromotions *int
	ApprovalMode      ApprovalMode
	UpdatedBy         *uuid.UUID
}

// defaults applied when a field is left at its zero value.
const (
	defaultMinIntervalSeconds = int64(24 * 60 * 60)
	defaultDriftThreshold     = 0.25
	defaultMaxAutoPromotions  = 2
)

// Normalize fills defaults. It does not validate; call Validate after.
func (in *UpsertPolicyInput) Normalize() {
	if in.MinIntervalSeconds == 0 {
		in.MinIntervalSeconds = defaultMinIntervalSeconds
	}
	if in.DriftThreshold == 0 {
		in.DriftThreshold = defaultDriftThreshold
	}
	if in.MaxAutoPromotions == nil {
		n := defaultMaxAutoPromotions
		in.MaxAutoPromotions = &n
	}
	if in.ApprovalMode == "" {
		in.ApprovalMode = ApprovalRequired
	}
}

// RunListParams paginates a capability's retraining history.
type RunListParams struct {
	CapabilityID uuid.UUID
	WorkspaceID  uuid.UUID
	Status       Status
	Page         int
	PageSize     int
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
