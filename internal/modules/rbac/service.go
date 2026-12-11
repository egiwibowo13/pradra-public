package rbac

import (
	"context"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Service implements RBAC: role listing, role assignment, and the permission
// check consumed by the RequirePermission middleware.
type Service struct {
	repo Repository
}

// NewService builds a Service backed by the given repository.
func NewService(r Repository) *Service {
	return &Service{repo: r}
}

// Check reports whether userID may perform action on resource at the given
// scope ids (plus the implicit platform scope). It implements
// httpserver.Authorizer.
func (s *Service) Check(ctx context.Context, userID uuid.UUID, action, resource string, scopeIDs []uuid.UUID) (bool, error) {
	if userID == (uuid.UUID{}) || action == "" || resource == "" {
		return false, nil
	}
	return s.repo.HasPermission(ctx, userID, action, resource, scopeIDs)
}

// ListRoles returns the predefined (non-custom) roles.
func (s *Service) ListRoles(ctx context.Context) ([]*Role, error) {
	return s.repo.ListRoles(ctx)
}

// AssignRole assigns a role to a user at a scope. organization/workspace scopes
// require a scope_id; platform scope must not have one.
func (s *Service) AssignRole(ctx context.Context, in AssignRoleInput) error {
	if in.UserID == (uuid.UUID{}) || in.RoleID == (uuid.UUID{}) {
		return domerr.New(domerr.CodeInvalidInput, "user_id and role_id are required")
	}
	switch in.ScopeType {
	case ScopePlatform:
		if in.ScopeID != nil {
			return domerr.New(domerr.CodeInvalidInput, "platform scope must not have a scope_id")
		}
	case ScopeOrganization, ScopeWorkspace:
		if in.ScopeID == nil || *in.ScopeID == (uuid.UUID{}) {
			return domerr.New(domerr.CodeInvalidInput, "organization/workspace scope requires a scope_id")
		}
	default:
		return domerr.New(domerr.CodeInvalidInput, "invalid scope_type")
	}
	return s.repo.AssignRole(ctx, in)
}

// MyOrganizationIDs reports which organizations userID may access without the
// platform-wide read:organization permission: the ids of every organization
// they hold an organization-scoped role in. isPlatformAdmin is true when the
// user holds any platform-scoped role, in which case ids is nil and the
// caller should treat them as having access to every organization (the same
// rule rbac.Service.Check already applies to a real permission check).
// Implements organization.OrgAccessResolver, wired in cmd/aiforge/main.go so
// the organization module doesn't import rbac directly.
func (s *Service) MyOrganizationIDs(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, bool, error) {
	roles, err := s.repo.ListUserRoles(ctx, userID)
	if err != nil {
		return nil, false, err
	}
	var ids []uuid.UUID
	for _, ur := range roles {
		if ur.ScopeType == ScopePlatform {
			return nil, true, nil
		}
		if ur.ScopeType == ScopeOrganization && ur.ScopeID != nil {
			ids = append(ids, *ur.ScopeID)
		}
	}
	return ids, false, nil
}

// AssignPlatformAdmin assigns the predefined platform_admin role to a user at
// platform scope. Used by the first-user bootstrap in the user module.
func (s *Service) AssignPlatformAdmin(ctx context.Context, userID uuid.UUID) error {
	role, err := s.repo.GetRoleByName(ctx, "platform_admin", ScopePlatform)
	if err != nil {
		return err
	}
	return s.repo.AssignRole(ctx, AssignRoleInput{
		UserID:    userID,
		RoleID:    role.ID,
		ScopeType: ScopePlatform,
	})
}
