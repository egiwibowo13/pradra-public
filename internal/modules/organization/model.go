package organization

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Status is the lifecycle state of an organization (docs/18-organization.md).
type Status string

const (
	// StatusProvisioned: created but not yet active.
	StatusProvisioned Status = "provisioned"
	// StatusActive: operational.
	StatusActive Status = "active"
	// StatusSuspended: temporarily disabled (billing, security, manual).
	StatusSuspended Status = "suspended"
	// StatusDeleted: removed; data retained per policy then purged.
	StatusDeleted Status = "deleted"
)

// Valid reports whether s is a known lifecycle state.
func (s Status) Valid() bool {
	switch s {
	case StatusProvisioned, StatusActive, StatusSuspended, StatusDeleted:
		return true
	}
	return false
}

// CanTransitionTo reports whether an organization in status s may move to target.
// The deleted state is terminal.
func (s Status) CanTransitionTo(target Status) bool {
	if s == StatusDeleted || target == StatusDeleted && s == StatusDeleted {
		return false
	}
	switch target {
	case StatusActive:
		return s == StatusProvisioned || s == StatusSuspended
	case StatusSuspended:
		return s == StatusActive
	case StatusDeleted:
		return s == StatusProvisioned || s == StatusActive || s == StatusSuspended
	}
	return false
}

// Organization is the tenant root entity (docs/18). All other AIForge resources
// belong to an organization.
type Organization struct {
	ID        uuid.UUID      `json:"id"`
	Name      string         `json:"name"`
	Slug      string         `json:"slug"`
	Status    Status         `json:"status"`
	OwnerID   *uuid.UUID     `json:"owner_id,omitempty"`
	Config    map[string]any `json:"config"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	UpdatedBy *uuid.UUID     `json:"updated_by,omitempty"`
	DeletedAt *time.Time     `json:"deleted_at,omitempty"`
}

// slugRe constrains slugs to lowercase kebab-case, 3–64 chars, alphanumeric
// edges. Slugs are the human-readable organization identifier.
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

// Slugify derives a slug candidate from a display name: lowercased,
// non-alphanumeric runs collapsed to a single '-', and trimmed of
// leading/trailing hyphens (dropped entirely if too long). It is a best-effort
// default for self-serve registration (P-109) — the result is not guaranteed
// valid (e.g. an all-symbol name yields ""); callers must still run it through
// ValidateSlug.
func Slugify(name string) string {
	lower := strings.ToLower(name)
	var b strings.Builder
	lastHyphen := false
	for _, r := range lower {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
			lastHyphen = false
		case !lastHyphen && b.Len() > 0:
			b.WriteRune('-')
			lastHyphen = true
		}
	}
	s := strings.TrimRight(b.String(), "-")
	if len(s) > 64 {
		s = strings.TrimRight(s[:64], "-")
	}
	return s
}

// ValidateConfig returns an error if cfg is not a JSON object. A nil config is
// treated as an empty object.
func ValidateConfig(cfg map[string]any) error {
	// map[string]any is by construction a JSON object; we only reject values
	// that cannot be re-marshalled (e.g. channels, funcs) to catch bad inputs.
	if _, err := json.Marshal(cfg); err != nil {
		return fmt.Errorf("invalid config: %w", err)
	}
	return nil
}

// CreateInput is the validated input for creating an organization.
type CreateInput struct {
	Name   string
	Slug   string
	Config map[string]any
}

// UpdateInput is the partial-update input. Nil fields are left untouched.
type UpdateInput struct {
	Name   *string
	Config *map[string]any
}

// ListParams controls pagination and optional filtering of organization lists.
type ListParams struct {
	Page     int
	PageSize int
	Status   Status // empty means all non-deleted statuses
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
