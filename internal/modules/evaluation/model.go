// Package evaluation implements the evaluation pipeline (P-050): running a
// held-out evaluation of a candidate model in the Python runtime, computing
// problem-type metrics, and persisting the report JSON for the acceptance
// gate (P-051) and audit.
//
// See docs/12-model-evaluation.md and plans/P-050-evaluation-pipeline.md.
package evaluation

import (
	"math"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Status is the evaluation job lifecycle state.
type Status string

const (
	StatusQueued    Status = "queued"
	StatusRunning   Status = "running"
	StatusSucceeded Status = "succeeded"
	StatusFailed    Status = "failed"
)

// Valid reports whether s is a known status.
func (s Status) Valid() bool {
	switch s {
	case StatusQueued, StatusRunning, StatusSucceeded, StatusFailed:
		return true
	}
	return false
}

// IsTerminal reports whether the status is final.
func (s Status) IsTerminal() bool { return s == StatusSucceeded || s == StatusFailed }

// Split is the train/validation/test split configuration forwarded to the
// Python runtime. The default mirrors the trainer's holdout so the test
// split is disjoint from the fitted rows.
type Split struct {
	TrainRatio      float64 `json:"train_ratio"`
	ValidationRatio float64 `json:"validation_ratio"`
	TestRatio       float64 `json:"test_ratio"`
	Seed            int     `json:"seed"`
}

// DefaultSplit returns the default 70/10/20 split with the trainer's seed.
func DefaultSplit() Split {
	return Split{TrainRatio: 0.7, ValidationRatio: 0.1, TestRatio: 0.2, Seed: 42}
}

// Validate returns a domain error if the split configuration is invalid.
func (sp Split) Validate() error {
	if sp.TestRatio <= 0 || sp.TestRatio >= 1 {
		return domerr.New(domerr.CodeInvalidInput, "split test_ratio must be in (0, 1)")
	}
	if sp.TrainRatio <= 0 || sp.ValidationRatio < 0 {
		return domerr.New(domerr.CodeInvalidInput, "split train_ratio must be > 0 and validation_ratio >= 0")
	}
	if math.Abs(sp.TrainRatio+sp.ValidationRatio+sp.TestRatio-1.0) > 1e-6 {
		return domerr.New(domerr.CodeInvalidInput, "split ratios must sum to 1.0")
	}
	return nil
}

// Job is a single evaluation run of a model.
type Job struct {
	ID          uuid.UUID      `json:"id"`
	WorkspaceID uuid.UUID      `json:"workspace_id"`
	ModelID     uuid.UUID      `json:"model_id"`
	Status      Status         `json:"status"`
	Split       Split          `json:"split"`
	Report      map[string]any `json:"report"`
	Error       string         `json:"error,omitempty"`
	CreatedBy   *uuid.UUID     `json:"created_by,omitempty"`
	CreatedAt   time.Time      `json:"created_at"`
	UpdatedAt   time.Time      `json:"updated_at"`
	StartedAt   *time.Time     `json:"started_at,omitempty"`
	FinishedAt  *time.Time     `json:"finished_at,omitempty"`
}

// SubmitInput is the input for submitting an evaluation.
type SubmitInput struct {
	WorkspaceID uuid.UUID
	ModelID     uuid.UUID
	Split       *Split // nil → DefaultSplit
	CreatedBy   *uuid.UUID
}

// ListParams controls pagination and optional filtering.
type ListParams struct {
	WorkspaceID uuid.UUID
	ModelID     uuid.UUID
	Status      Status
	Page        int
	PageSize    int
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
