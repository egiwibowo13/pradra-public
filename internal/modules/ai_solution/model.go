// Package ai_solution implements the AI Solution module (P-020): a business
// problem container scoped to a workspace, with a draft → active → deprecated
// → archived lifecycle. Capabilities are attached in P-021.
//
// See docs/05-ai-solution.md and plans/P-020-ai-solution-crud.md.
package ai_solution

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Status is the lifecycle state of an AI Solution (docs/05).
type Status string

const (
	StatusDraft      Status = "draft"
	StatusActive     Status = "active"
	StatusDeprecated Status = "deprecated"
	StatusArchived   Status = "archived"
)

// Valid reports whether s is a known lifecycle state.
func (s Status) Valid() bool {
	switch s {
	case StatusDraft, StatusActive, StatusDeprecated, StatusArchived:
		return true
	}
	return false
}

// Solution is a business-problem container within a workspace.
type Solution struct {
	ID             uuid.UUID      `json:"id"`
	WorkspaceID    uuid.UUID      `json:"workspace_id"`
	Name           string         `json:"name"`
	Description    string         `json:"description"`
	BusinessDomain string         `json:"business_domain"`
	Status         Status         `json:"status"`
	Metadata       map[string]any `json:"metadata"`
	// IsDefaultGenerative marks the per-workspace AI Studio system solution
	// (P-147): the container generative capabilities are auto-attached to. It is
	// locked from rename/archive/delete so the managed container can't be broken
	// out from under the capabilities it holds.
	IsDefaultGenerative bool `json:"is_default_generative"`
	// IsSample marks a seeded onboarding template solution (P-018). Sample
	// solutions are excluded from the plan quota count (CountByOrg) so the
	// seeded set never locks a `regular` user out of creating their own.
	IsSample  bool       `json:"is_sample"`
	OwnerID   *uuid.UUID `json:"owner_id,omitempty"`
	Version   int        `json:"version"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	UpdatedBy *uuid.UUID `json:"updated_by,omitempty"`
	DeletedAt *time.Time `json:"deleted_at,omitempty"`
}

// ValidateName returns an error if name is not a valid solution name.
func ValidateName(name string) error {
	n := strings.TrimSpace(name)
	if n == "" {
		return fmt.Errorf("name is required")
	}
	if len(n) > 128 {
		return fmt.Errorf("name must be at most 128 characters")
	}
	return nil
}

// ValidateMetadata returns an error if metadata cannot be marshalled to JSON.
func ValidateMetadata(m map[string]any) error {
	if _, err := json.Marshal(m); err != nil {
		return fmt.Errorf("invalid metadata: %w", err)
	}
	return nil
}

// CreateInput is the validated input for creating a solution.
type CreateInput struct {
	WorkspaceID    uuid.UUID
	Name           string
	Description    string
	BusinessDomain string
	Metadata       map[string]any
	OwnerID        *uuid.UUID
	// IsSample is set only by the onboarding seeder (P-018); the public HTTP
	// create path never populates it, so a caller cannot mint a quota-exempt
	// solution.
	IsSample bool
}

// UpdateInput is the partial-update input. Nil fields are untouched.
type UpdateInput struct {
	Name           *string
	Description    *string
	BusinessDomain *string
	Metadata       *map[string]any
	OwnerID        *uuid.UUID // nil pointer = clear; absent = untouched (see service)
}

// ListParams controls pagination and optional filtering of solution lists.
// WorkspaceID is required — solutions are always workspace-scoped.
type ListParams struct {
	WorkspaceID uuid.UUID
	Page        int
	PageSize    int
	Status      Status // empty means all non-deleted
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
