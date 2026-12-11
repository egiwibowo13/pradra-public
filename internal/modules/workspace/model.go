// Package workspace implements the workspace module: a collaboration and
// isolation boundary within an organization that groups AI solutions, members,
// and resources. P-011 delivers the repository (pgx), service layer, HTTP
// handlers under /api/v1/workspaces, and membership operations. RBAC
// enforcement arrives in P-014.
//
// See docs/19-workspace.md and plans/P-011-workspace-module.md.
package workspace

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Status is the lifecycle state of a workspace (docs/19-workspace.md).
type Status string

const (
	// StatusActive: operational; members can use it.
	StatusActive Status = "active"
	// StatusArchived: read-only; no new resources can be created.
	StatusArchived Status = "archived"
	// StatusDeleted: removed; data retained per policy then purged.
	StatusDeleted Status = "deleted"
)

// Valid reports whether s is a known workspace lifecycle state.
func (s Status) Valid() bool {
	switch s {
	case StatusActive, StatusArchived, StatusDeleted:
		return true
	}
	return false
}

// MemberStatus is the membership state of a user within a workspace.
type MemberStatus string

const (
	MemberActive    MemberStatus = "active"
	MemberSuspended MemberStatus = "suspended"
)

// Workspace is a logical boundary within an organization (docs/19).
type Workspace struct {
	ID             uuid.UUID      `json:"id"`
	OrganizationID uuid.UUID      `json:"organization_id"`
	Name           string         `json:"name"`
	Slug           string         `json:"slug"`
	Status         Status         `json:"status"`
	Config         map[string]any `json:"config"`
	CreatedAt      time.Time      `json:"created_at"`
	UpdatedAt      time.Time      `json:"updated_at"`
	UpdatedBy      *uuid.UUID     `json:"updated_by,omitempty"`
	DeletedAt      *time.Time     `json:"deleted_at,omitempty"`
}

// Member is a user's membership in a workspace. RoleID is an optional stub
// until RBAC enforcement lands in P-014.
type Member struct {
	ID          uuid.UUID    `json:"id"`
	WorkspaceID uuid.UUID    `json:"workspace_id"`
	UserID      uuid.UUID    `json:"user_id"`
	RoleID      *uuid.UUID   `json:"role_id,omitempty"`
	Status      MemberStatus `json:"status"`
	CreatedAt   time.Time    `json:"created_at"`
	UpdatedAt   time.Time    `json:"updated_at"`
	UpdatedBy   *uuid.UUID   `json:"updated_by,omitempty"`
}

// slugRe constrains workspace slugs the same way as organization slugs:
// lowercase kebab-case, 3–64 chars, alphanumeric edges. Slugs are unique per
// organization, not globally.
var slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,62}[a-z0-9]$`)

// ValidateSlug returns an error if s is not a valid slug.
func ValidateSlug(s string) error {
	if !slugRe.MatchString(s) {
		return fmt.Errorf("invalid slug: must be 3-64 lowercase kebab-case (a-z0-9 and '-'), got %q", s)
	}
	if strings.Contains(s, "--") {
		return fmt.Errorf("invalid slug: must not contain consecutive hyphens, got %q", s)
	}
	return nil
}

// ValidateConfig returns an error if cfg cannot be marshalled to JSON.
func ValidateConfig(cfg map[string]any) error {
	if _, err := json.Marshal(cfg); err != nil {
		return fmt.Errorf("invalid config: %w", err)
	}
	return nil
}

// CreateWorkspaceInput is the validated input for creating a workspace.
type CreateWorkspaceInput struct {
	OrganizationID uuid.UUID
	Name           string
	Slug           string
	Config         map[string]any
}

// UpdateWorkspaceInput is the partial-update input. Nil fields are untouched.
type UpdateWorkspaceInput struct {
	Name   *string
	Config *map[string]any
}

// ListParams controls pagination and optional filtering of workspace lists.
// OrganizationID is required — workspaces are always org-scoped (isolation).
type ListParams struct {
	OrganizationID uuid.UUID
	Page           int
	PageSize       int
	Status         Status // empty means all non-deleted statuses
}

// Normalize applies defaults and clamps bounds. Page becomes ≥1, PageSize
// becomes 1–100 (default 20).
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

// AddMemberInput is the validated input for adding a workspace member.
type AddMemberInput struct {
	WorkspaceID uuid.UUID
	UserID      uuid.UUID
	RoleID      *uuid.UUID // optional stub; enforced in P-014
}
