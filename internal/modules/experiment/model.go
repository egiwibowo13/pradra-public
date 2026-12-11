// Package experiment implements experiment tracking (P-043): recording
// params, metrics, logs, and artifacts for each training run, with
// comparison and filtering. One job → one experiment.
//
// See docs/11-experiment-tracking.md and plans/P-043-experiment-tracking.md.
package experiment

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Status mirrors the training job outcome.
type Status string

const (
	StatusRunning   Status = "running"
	StatusSucceeded Status = "succeeded"
	StatusFailed    Status = "failed"
	StatusCancelled Status = "cancelled"
)

// Valid reports whether s is a known status.
func (s Status) Valid() bool {
	switch s {
	case StatusRunning, StatusSucceeded, StatusFailed, StatusCancelled:
		return true
	}
	return false
}

// Experiment is a single recorded training run.
type Experiment struct {
	ID                  uuid.UUID      `json:"id"`
	WorkspaceID         uuid.UUID      `json:"workspace_id"`
	JobID               uuid.UUID      `json:"job_id"`
	FeatureSetVersionID uuid.UUID      `json:"feature_set_version_id"`
	Algorithm           string         `json:"algorithm"`
	Params              map[string]any `json:"params"`
	Metrics             map[string]any `json:"metrics"`
	Status              Status         `json:"status"`
	LogsRef             string         `json:"logs_ref"`
	ArtifactRef         string         `json:"artifact_ref"`
	Error               string         `json:"error,omitempty"`
	CreatedBy           *uuid.UUID     `json:"created_by,omitempty"`
	CreatedAt           time.Time      `json:"created_at"`
	UpdatedAt           time.Time      `json:"updated_at"`
	EndedAt             *time.Time     `json:"ended_at,omitempty"`
}

// CreateInput is the input for creating an experiment when a job starts.
type CreateInput struct {
	WorkspaceID         uuid.UUID
	JobID               uuid.UUID
	FeatureSetVersionID uuid.UUID
	Algorithm           string
	Params              map[string]any
	CreatedBy           *uuid.UUID
}

// FinalizeInput finalizes an experiment when its job completes.
type FinalizeInput struct {
	Metrics     map[string]any
	Status      Status
	LogsRef     string
	ArtifactRef string
	Error       string
}

// ListParams controls pagination and optional filtering.
type ListParams struct {
	WorkspaceID uuid.UUID
	Status      Status
	Algorithm   string
	From        *time.Time // created_at >= From
	To          *time.Time // created_at <= To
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

// CompareResult is the diff of two experiments' params and metrics.
type CompareResult struct {
	A          *Experiment `json:"a"`
	B          *Experiment `json:"b"`
	ParamDiff  []FieldDiff `json:"param_diff"`
	MetricDiff []FieldDiff `json:"metric_diff"`
}

// FieldDiff is a single key where two experiments differ.
type FieldDiff struct {
	Field string `json:"field"`
	A     any    `json:"a"`
	B     any    `json:"b"`
}

// ValidateAlgorithm returns an error if algorithm is empty.
func ValidateAlgorithm(a string) error {
	if strings.TrimSpace(a) == "" {
		return fmt.Errorf("algorithm is required")
	}
	return nil
}

// marshalJSON helper for jsonb columns.
func marshalJSON(v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if len(b) == 0 {
		return []byte("{}"), nil
	}
	return b, nil
}
