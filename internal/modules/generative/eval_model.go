package generative

import (
	"time"

	"github.com/google/uuid"
)

// GoldenSet is a versioned collection of curated evaluation examples for a
// generative capability (P-142). One set is active at a time; a run records the
// exact set version it scored against, the same "everything versioned" posture
// prompts have.
type GoldenSet struct {
	ID           uuid.UUID       `json:"id"`
	CapabilityID uuid.UUID       `json:"capability_id"`
	Version      int             `json:"version"`
	Description  string          `json:"description"`
	Active       bool            `json:"active"`
	Examples     []GoldenExample `json:"examples,omitempty"`
	CreatedAt    time.Time       `json:"created_at"`
	UpdatedAt    time.Time       `json:"updated_at"`
	CreatedBy    *uuid.UUID      `json:"created_by,omitempty"`
}

// GoldenExample is one input + reference-output pair. For extraction the
// reference is a field map (the expected structured output); for generation the
// reference is the expected text under the capability's primary output field (or
// a "reference"/"text" key).
type GoldenExample struct {
	ID        uuid.UUID      `json:"id"`
	Inputs    map[string]any `json:"inputs"`
	Reference map[string]any `json:"reference"`
	CreatedAt time.Time      `json:"created_at,omitempty"`
}

// CreateGoldenSetInput adds a new golden set version (and optionally its examples).
type CreateGoldenSetInput struct {
	CapabilityID uuid.UUID
	Description  string
	Examples     []GoldenExample
	// Activate makes the new set the one evaluation runs against immediately.
	Activate  bool
	CreatedBy *uuid.UUID
}

// EvalConfig is the per-capability evaluation configuration: the optional judge
// adapter, the versioned rubric, and the content filter. It is separate from the
// golden set because it is orthogonal — a judge grades outputs, the golden set is
// the non-LLM anchor.
type EvalConfig struct {
	CapabilityID   uuid.UUID     `json:"capability_id"`
	JudgeAdapterID *uuid.UUID    `json:"judge_adapter_id,omitempty"`
	Rubric         string        `json:"rubric"`
	RubricVersion  int           `json:"rubric_version"`
	ContentFilter  ContentFilter `json:"content_filter"`
	UpdatedAt      time.Time     `json:"updated_at"`
	UpdatedBy      *uuid.UUID    `json:"updated_by,omitempty"`
}

// UpsertEvalConfigInput replaces a capability's evaluation config. rubric_version
// is bumped by the service only when the rubric text actually changes, so a run
// records which rubric graded it.
type UpsertEvalConfigInput struct {
	CapabilityID   uuid.UUID
	JudgeAdapterID *uuid.UUID
	Rubric         string
	ContentFilter  ContentFilter
	UpdatedBy      *uuid.UUID
}

// EvalStatus is an evaluation run's lifecycle state.
type EvalStatus string

const (
	EvalRunning   EvalStatus = "running"
	EvalSucceeded EvalStatus = "succeeded"
	EvalFailed    EvalStatus = "failed"
)

// EvalRun is one evaluation of a capability's prompt version against its golden
// set. report.metrics is what the P-051 acceptance gate reads, unchanged.
type EvalRun struct {
	ID               uuid.UUID      `json:"id"`
	CapabilityID     uuid.UUID      `json:"capability_id"`
	PromptVersion    int            `json:"prompt_version"`
	GoldenSetID      *uuid.UUID     `json:"golden_set_id,omitempty"`
	GoldenSetVersion int            `json:"golden_set_version"`
	Status           EvalStatus     `json:"status"`
	Report           map[string]any `json:"report"`
	JudgeModel       string         `json:"judge_model,omitempty"`
	RubricVersion    int            `json:"rubric_version"`
	ExamplesCount    int            `json:"examples_count"`
	Error            string         `json:"error,omitempty"`
	CreatedAt        time.Time      `json:"created_at"`
	UpdatedAt        time.Time      `json:"updated_at"`
	FinishedAt       *time.Time     `json:"finished_at,omitempty"`
}

// RunEvalInput requests an evaluation run. PromptVersion 0 means the active
// prompt version.
type RunEvalInput struct {
	CapabilityID  uuid.UUID
	PromptVersion int
}

// EvalListParams paginates a capability's evaluation runs.
type EvalListParams struct {
	CapabilityID uuid.UUID
	Page         int
	PageSize     int
}

// Normalize applies defaults and clamps bounds.
func (p *EvalListParams) Normalize() {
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
func (p EvalListParams) Offset() int { return (p.Page - 1) * p.PageSize }
