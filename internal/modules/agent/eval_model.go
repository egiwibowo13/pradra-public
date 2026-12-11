package agent

import (
	"strconv"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Named evaluation metrics (P-162). report["metrics"] carries exactly these,
// so the P-051 acceptance gate reads an agent evaluation like any other.
const (
	MetricTaskSuccessRate = "task_success_rate"
	MetricAvgSteps        = "avg_steps"
	MetricAvgCostUSD      = "avg_cost_usd"
	MetricViolationCount  = "violation_count"
	MetricGoldenGoalScore = "golden_goal_score"
)

// GoldenGoal is one goal + expected-outcome pair.
type GoldenGoal struct {
	// Goal is the contract-shaped input the run starts with.
	Goal map[string]any `json:"goal"`
	// Expected is the subset of output fields a successful run must produce
	// (exact match; numbers within a small tolerance).
	Expected map[string]any `json:"expected"`
}

// GoldenSet is a versioned collection of golden goals. One set is active at a
// time; a run records the exact set version it scored against.
type GoldenSet struct {
	ID           uuid.UUID    `json:"id"`
	CapabilityID uuid.UUID    `json:"capability_id"`
	Version      int          `json:"version"`
	Description  string       `json:"description"`
	Goals        []GoldenGoal `json:"goals"`
	Active       bool         `json:"active"`
	CreatedAt    time.Time    `json:"created_at"`
	UpdatedAt    time.Time    `json:"updated_at"`
	CreatedBy    *uuid.UUID   `json:"created_by,omitempty"`
}

// CreateGoldenSetInput adds a new golden set version.
type CreateGoldenSetInput struct {
	CapabilityID uuid.UUID
	Description  string
	Goals        []GoldenGoal
	Activate     bool
	CreatedBy    *uuid.UUID
}

// Validate refuses an empty or malformed set.
func (in CreateGoldenSetInput) Validate() error {
	if len(in.Goals) == 0 {
		return domerr.New(domerr.CodeInvalidInput, "a golden goal set must have at least one goal")
	}
	for i, g := range in.Goals {
		if len(g.Goal) == 0 {
			return domerr.NewWithDetails(domerr.CodeInvalidInput, "invalid golden goal",
				domerr.Detail{Field: "goals", Issue: "goal " + itoa(i) + " has no goal input"})
		}
		if len(g.Expected) == 0 {
			return domerr.NewWithDetails(domerr.CodeInvalidInput, "invalid golden goal",
				domerr.Detail{Field: "goals", Issue: "goal " + itoa(i) + " has no expected outcome"})
		}
	}
	return nil
}

func itoa(i int) string { return strconv.Itoa(i) }

// EvalStatus is an evaluation run's lifecycle state.
type EvalStatus string

const (
	EvalRunning   EvalStatus = "running"
	EvalSucceeded EvalStatus = "succeeded"
	EvalFailed    EvalStatus = "failed"
)

// EvalRun is one evaluation of an agent against its active golden goal set.
type EvalRun struct {
	ID               uuid.UUID      `json:"id"`
	CapabilityID     uuid.UUID      `json:"capability_id"`
	GoldenSetID      uuid.UUID      `json:"golden_set_id"`
	GoldenSetVersion int            `json:"golden_set_version"`
	Status           EvalStatus     `json:"status"`
	Report           map[string]any `json:"report,omitempty"`
	GoalsCount       int            `json:"goals_count"`
	Error            string         `json:"error,omitempty"`
	CreatedAt        time.Time      `json:"created_at"`
	UpdatedAt        time.Time      `json:"updated_at"`
	FinishedAt       *time.Time     `json:"finished_at,omitempty"`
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
