// Package audit implements the append-only audit log (P-015): an async emitter
// records mutating API actions and auth events, a query endpoint lists them
// with filters, and a database trigger enforces immutability (migration 0005).
//
// See docs/25-security.md and plans/P-015-audit-log.md.
package audit

import (
	"time"

	"github.com/google/uuid"
)

// ActorType classifies who performed an audited action.
type ActorType string

const (
	ActorUser      ActorType = "user"
	ActorService   ActorType = "service"
	ActorSystem    ActorType = "system"
	ActorAnonymous ActorType = "anonymous"
)

// Event is a single auditable action to be recorded.
type Event struct {
	OrganizationID *uuid.UUID     `json:"organization_id,omitempty"`
	ActorID        *uuid.UUID     `json:"actor_id,omitempty"`
	ActorType      ActorType      `json:"actor_type"`
	Action         string         `json:"action"`
	ResourceType   string         `json:"resource_type"`
	ResourceID     *uuid.UUID     `json:"resource_id,omitempty"`
	Details        map[string]any `json:"details,omitempty"`
	IP             string         `json:"ip,omitempty"`
	RequestID      string         `json:"request_id,omitempty"`
}

// AuditLog is a persisted audit row.
type AuditLog struct {
	ID             uuid.UUID      `json:"id"`
	OrganizationID *uuid.UUID     `json:"organization_id,omitempty"`
	ActorID        *uuid.UUID     `json:"actor_id,omitempty"`
	ActorType      ActorType      `json:"actor_type"`
	Action         string         `json:"action"`
	ResourceType   string         `json:"resource_type"`
	ResourceID     *uuid.UUID     `json:"resource_id,omitempty"`
	Details        map[string]any `json:"details"`
	IP             *string        `json:"ip,omitempty"`
	RequestID      *string        `json:"request_id,omitempty"`
	CreatedAt      time.Time      `json:"created_at"`
}

// ListParams controls filtered, paginated audit queries.
type ListParams struct {
	ActorID      *uuid.UUID
	Action       string
	ResourceType string
	ResourceID   *uuid.UUID
	From         *time.Time
	To           *time.Time
	Page         int
	PageSize     int
}

// Normalize applies pagination defaults and clamps bounds.
func (p *ListParams) Normalize() {
	if p.Page < 1 {
		p.Page = 1
	}
	if p.PageSize < 1 {
		p.PageSize = 50
	}
	if p.PageSize > 200 {
		p.PageSize = 200
	}
}

// Offset returns the SQL offset for the normalized page.
func (p ListParams) Offset() int { return (p.Page - 1) * p.PageSize }
