// Package rbac implements role-based access control (P-014): predefined
// roles and permissions (seeded by migration 0004), role assignment, and the
// permission check used by the RequirePermission middleware. Permissions are
// expressed as action:resource (e.g. "read:workspace") per docs/21.
//
// See docs/21-role-permission.md and plans/P-014-rbac-roles-permissions.md.
package rbac

import (
	"time"

	"github.com/google/uuid"
)

// ScopeType is the level at which a role assignment applies.
type ScopeType string

const (
	ScopePlatform     ScopeType = "platform"
	ScopeOrganization ScopeType = "organization"
	ScopeWorkspace    ScopeType = "workspace"
)

// Role is a named bundle of permissions.
type Role struct {
	ID             uuid.UUID  `json:"id"`
	Name           string     `json:"name"`
	Scope          ScopeType  `json:"scope"`
	IsCustom       bool       `json:"is_custom"`
	OrganizationID *uuid.UUID `json:"organization_id,omitempty"`
	Description    string     `json:"description"`
	CreatedAt      time.Time  `json:"created_at"`
}

// Permission is the atomic right to perform an action on a resource.
type Permission struct {
	ID          uuid.UUID `json:"id"`
	Action      string    `json:"action"`
	Resource    string    `json:"resource"`
	Description string    `json:"description"`
}

// UserRole is a user's role assignment at a scope.
type UserRole struct {
	ID        uuid.UUID  `json:"id"`
	UserID    uuid.UUID  `json:"user_id"`
	RoleID    uuid.UUID  `json:"role_id"`
	ScopeType ScopeType  `json:"scope_type"`
	ScopeID   *uuid.UUID `json:"scope_id,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
}

// AssignRoleInput is the validated input for assigning a role to a user.
type AssignRoleInput struct {
	UserID    uuid.UUID
	RoleID    uuid.UUID
	ScopeType ScopeType
	ScopeID   *uuid.UUID
}
