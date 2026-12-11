package workspace

import (
	"context"
	"strings"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// QuotaGuard checks a resource-count entitlement before create (P-190).
// Satisfied by *subscription.Service.Check; wired in main so this module does
// not import subscription. A nil guard disables enforcement. Workspaces are
// org-scoped already, so no org resolver is needed.
type QuotaGuard interface {
	Check(ctx context.Context, orgID uuid.UUID, key string, current int) error
}

// Service contains the business logic for workspaces and their members: input
// validation, lifecycle enforcement, and orchestration of the repository.
type Service struct {
	repo  Repository
	quota QuotaGuard // optional
}

// NewService builds a Service backed by the given repository.
func NewService(r Repository) *Service {
	return &Service{repo: r}
}

// SetQuotaGuard wires the subscription entitlement check (P-190). Optional.
func (s *Service) SetQuotaGuard(q QuotaGuard) { s.quota = q }

// Create validates input and creates a new workspace in the active state under
// the given organization. Organization existence is enforced by the database
// foreign key and surfaced as a not-found error.
func (s *Service) Create(ctx context.Context, in CreateWorkspaceInput) (*Workspace, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return nil, domerr.New(domerr.CodeInvalidInput, "name is required")
	}
	if in.OrganizationID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "organization_id is required")
	}
	if err := ValidateSlug(in.Slug); err != nil {
		return nil, domerr.New(domerr.CodeInvalidInput, err.Error())
	}
	if in.Config == nil {
		in.Config = map[string]any{}
	}
	if err := ValidateConfig(in.Config); err != nil {
		return nil, domerr.New(domerr.CodeInvalidInput, err.Error())
	}
	if s.quota != nil {
		current, err := s.repo.CountByOrg(ctx, in.OrganizationID)
		if err != nil {
			return nil, err
		}
		if err := s.quota.Check(ctx, in.OrganizationID, "max_workspaces", current); err != nil {
			return nil, err
		}
	}
	return s.repo.CreateWorkspace(ctx, in)
}

// Get returns the workspace with the given id.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Workspace, error) {
	return s.repo.GetWorkspace(ctx, id)
}

// List returns a page of workspaces within the given organization. The
// organization scope is mandatory — this is the query-level isolation required
// by the plan.
func (s *Service) List(ctx context.Context, p ListParams) ([]*Workspace, int, error) {
	if p.OrganizationID == (uuid.UUID{}) {
		return nil, 0, domerr.New(domerr.CodeInvalidInput, "organization_id is required")
	}
	if p.Status != "" && !p.Status.Valid() {
		return nil, 0, domerr.New(domerr.CodeInvalidInput, "invalid status filter")
	}
	return s.repo.ListWorkspaces(ctx, p)
}

// Update applies a partial update to name and/or config.
func (s *Service) Update(ctx context.Context, id uuid.UUID, in UpdateWorkspaceInput) (*Workspace, error) {
	if in.Name != nil {
		t := strings.TrimSpace(*in.Name)
		if t == "" {
			return nil, domerr.New(domerr.CodeInvalidInput, "name must not be empty")
		}
		in.Name = &t
	}
	if in.Config != nil {
		if err := ValidateConfig(*in.Config); err != nil {
			return nil, domerr.New(domerr.CodeInvalidInput, err.Error())
		}
	}
	return s.repo.UpdateWorkspace(ctx, id, in)
}

// Archive moves an active workspace to the archived state.
func (s *Service) Archive(ctx context.Context, id uuid.UUID) (*Workspace, error) {
	return s.transitionFrom(ctx, id, StatusActive, StatusArchived,
		"only active workspaces can be archived")
}

// Restore moves an archived workspace back to the active state.
func (s *Service) Restore(ctx context.Context, id uuid.UUID) (*Workspace, error) {
	return s.transitionFrom(ctx, id, StatusArchived, StatusActive,
		"only archived workspaces can be restored")
}

// Delete soft-deletes a workspace. Any non-deleted state may transition to
// deleted.
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	w, err := s.repo.GetWorkspace(ctx, id)
	if err != nil {
		return err
	}
	if w.Status == StatusDeleted {
		return domerr.New(domerr.CodeInvalidInput, "workspace is already deleted")
	}
	return s.repo.DeleteWorkspace(ctx, id)
}

func (s *Service) transitionFrom(
	ctx context.Context,
	id uuid.UUID,
	from, to Status,
	errMsg string,
) (*Workspace, error) {
	w, err := s.repo.GetWorkspace(ctx, id)
	if err != nil {
		return nil, err
	}
	if w.Status != from {
		return nil, domerr.New(domerr.CodeInvalidInput, errMsg)
	}
	return s.repo.UpdateWorkspaceStatus(ctx, id, to)
}

// --- Membership -------------------------------------------------------------

// AddMember adds a user to a workspace with an optional role. The workspace and
// user must exist (enforced by foreign keys); a duplicate membership is a
// conflict.
func (s *Service) AddMember(ctx context.Context, in AddMemberInput) (*Member, error) {
	if in.WorkspaceID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "workspace_id is required")
	}
	if in.UserID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "user_id is required")
	}
	return s.repo.AddMember(ctx, in)
}

// RemoveMember removes a user from a workspace.
func (s *Service) RemoveMember(ctx context.Context, workspaceID, userID uuid.UUID) error {
	if workspaceID == (uuid.UUID{}) || userID == (uuid.UUID{}) {
		return domerr.New(domerr.CodeInvalidInput, "workspace_id and user_id are required")
	}
	return s.repo.RemoveMember(ctx, workspaceID, userID)
}

// ListMembers returns all members of a workspace.
func (s *Service) ListMembers(ctx context.Context, workspaceID uuid.UUID) ([]*Member, error) {
	if workspaceID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "workspace_id is required")
	}
	return s.repo.ListMembers(ctx, workspaceID)
}
