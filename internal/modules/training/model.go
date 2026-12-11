// Package training implements the training job orchestration module (P-040):
// submitting, queueing, dispatching, and lifecycle management of training
// jobs. The Python training runtime arrives in P-041; algorithms in P-042.
//
// See docs/10-training-engine.md and plans/P-040-training-job-orchestration.md.
package training

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Status is the lifecycle state of a training job (docs/10).
type Status string

const (
	StatusQueued    Status = "queued"
	StatusRunning   Status = "running"
	StatusSucceeded Status = "succeeded"
	StatusFailed    Status = "failed"
	StatusCancelled Status = "cancelled"
)

// Valid reports whether s is a known status.
func (s Status) Valid() bool {
	switch s {
	case StatusQueued, StatusRunning, StatusSucceeded, StatusFailed, StatusCancelled:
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

// CanTransitionTo reports whether transitioning from s to next is allowed.
func (s Status) CanTransitionTo(next Status) bool {
	switch s {
	case StatusQueued:
		return next == StatusRunning || next == StatusCancelled || next == StatusFailed
	case StatusRunning:
		return next == StatusSucceeded || next == StatusFailed || next == StatusCancelled
	case StatusFailed:
		return next == StatusQueued // retry
	default:
		return false
	}
}

// Job is a single asynchronous training run.
type Job struct {
	ID                  uuid.UUID      `json:"id"`
	WorkspaceID         uuid.UUID      `json:"workspace_id"`
	FeatureSetVersionID uuid.UUID      `json:"feature_set_version_id"`
	Algorithm           string         `json:"algorithm"`
	Hyperparams         map[string]any `json:"hyperparams"`
	Status              Status         `json:"status"`
	Result              map[string]any `json:"result"`
	Error               string         `json:"error,omitempty"`
	Attempt             int            `json:"attempt"`
	MaxAttempts         int            `json:"max_attempts"`
	CreatedBy           *uuid.UUID     `json:"created_by,omitempty"`
	CreatedAt           time.Time      `json:"created_at"`
	UpdatedAt           time.Time      `json:"updated_at"`
	StartedAt           *time.Time     `json:"started_at,omitempty"`
	FinishedAt          *time.Time     `json:"finished_at,omitempty"`
}

// ValidateAlgorithm returns an error if algorithm is not a non-empty name.
func ValidateAlgorithm(a string) error {
	a = strings.TrimSpace(a)
	if a == "" {
		return fmt.Errorf("algorithm is required")
	}
	if len(a) > 64 {
		return fmt.Errorf("algorithm must be at most 64 characters")
	}
	return nil
}

// ValidateHyperparams returns an error if hyperparams cannot be marshalled.
func ValidateHyperparams(h map[string]any) error {
	if _, err := json.Marshal(h); err != nil {
		return fmt.Errorf("invalid hyperparams: %w", err)
	}
	return nil
}

// SubmitInput is the validated input for submitting a training job.
type SubmitInput struct {
	WorkspaceID         uuid.UUID
	FeatureSetVersionID uuid.UUID
	Algorithm           string
	Hyperparams         map[string]any
	MaxAttempts         int
	CreatedBy           *uuid.UUID
}

// ListParams controls pagination and optional filtering of job lists.
// WorkspaceID is required — jobs are always workspace-scoped.
type ListParams struct {
	WorkspaceID uuid.UUID
	Page        int
	PageSize    int
	Status      Status // empty means all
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
