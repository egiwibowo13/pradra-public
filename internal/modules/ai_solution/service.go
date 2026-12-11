package ai_solution

import (
	"context"
	"strings"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// QuotaGuard checks a resource-count entitlement before create (P-190).
// Satisfied by *subscription.Service.Check; wired in main so this module does
// not import subscription. A nil guard disables enforcement.
type QuotaGuard interface {
	Check(ctx context.Context, orgID uuid.UUID, key string, current int) error
}

// OrgResolver maps a workspace to its owning org so the org-scoped solution
// quota can be enforced from a workspace-scoped create. Satisfied by a
// workspace.Service adapter in main.
type OrgResolver interface {
	OrgOfWorkspace(ctx context.Context, workspaceID uuid.UUID) (uuid.UUID, error)
}

// Service contains the business logic for AI solutions.
type Service struct {
	repo  Repository
	quota QuotaGuard  // optional
	orgs  OrgResolver // optional; required for quota enforcement
}

// NewService builds a Service backed by the given repository.
func NewService(r Repository) *Service {
	return &Service{repo: r}
}

// SetQuotaGuard wires the subscription entitlement check (P-190). Optional.
func (s *Service) SetQuotaGuard(q QuotaGuard) { s.quota = q }

// SetOrgResolver wires workspace→org resolution used by the quota check.
func (s *Service) SetOrgResolver(o OrgResolver) { s.orgs = o }

// Create validates input and creates a new solution in the draft state.
func (s *Service) Create(ctx context.Context, in CreateInput) (*Solution, error) {
	in.Name = strings.TrimSpace(in.Name)
	if err := ValidateName(in.Name); err != nil {
		return nil, domerr.New(domerr.CodeInvalidInput, err.Error())
	}
	if in.WorkspaceID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "workspace_id is required")
	}
	if in.Metadata == nil {
		in.Metadata = map[string]any{}
	}
	if err := ValidateMetadata(in.Metadata); err != nil {
		return nil, domerr.New(domerr.CodeInvalidInput, err.Error())
	}
	if err := s.enforceSolutionQuota(ctx, in.WorkspaceID); err != nil {
		return nil, err
	}
	return s.repo.Create(ctx, in)
}

// enforceSolutionQuota blocks creating a solution beyond the org's plan limit
// (P-190, max_solutions). No-op when the guard/resolver aren't wired.
func (s *Service) enforceSolutionQuota(ctx context.Context, workspaceID uuid.UUID) error {
	if s.quota == nil || s.orgs == nil {
		return nil
	}
	orgID, err := s.orgs.OrgOfWorkspace(ctx, workspaceID)
	if err != nil {
		return err
	}
	current, err := s.repo.CountByOrg(ctx, orgID)
	if err != nil {
		return err
	}
	return s.quota.Check(ctx, orgID, "max_solutions", current)
}

// DefaultGenerativeName is the managed name of the per-workspace AI Studio
// system solution (P-147).
const DefaultGenerativeName = "AI Studio"

// EnsureDefaultGenerative returns the workspace's AI Studio system solution,
// lazily provisioning it on first use. Used by the generative-capability create
// path so a user never has to pick a solution.
func (s *Service) EnsureDefaultGenerative(ctx context.Context, workspaceID uuid.UUID) (*Solution, error) {
	if workspaceID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "workspace_id is required")
	}
	return s.repo.EnsureDefaultGenerative(ctx, workspaceID, DefaultGenerativeName)
}

// SolutionInWorkspace reports whether a solution exists and belongs to the given
// workspace — used to validate an "advanced" solution override before attaching
// a generative capability to it.
func (s *Service) SolutionInWorkspace(ctx context.Context, solutionID, workspaceID uuid.UUID) (bool, error) {
	sol, err := s.repo.GetByID(ctx, solutionID)
	if err != nil {
		if de := domerr.As(err); de != nil && de.Code == domerr.CodeNotFound {
			return false, nil
		}
		return false, err
	}
	return sol.WorkspaceID == workspaceID, nil
}

// Get returns the solution with the given id.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Solution, error) {
	return s.repo.GetByID(ctx, id)
}

// HasSample reports whether a workspace already holds a seeded sample solution
// (P-018 onboarding idempotency).
func (s *Service) HasSample(ctx context.Context, workspaceID uuid.UUID) (bool, error) {
	return s.repo.HasSample(ctx, workspaceID)
}

// errSystemSolution refuses a mutation of the AI Studio system solution. It is a
// managed container: renaming or archiving it would orphan or confuse the
// generative capabilities it holds, so those operations are blocked (P-147).
func errSystemSolution(action string) error {
	return domerr.New(domerr.CodeInvalidInput,
		"the AI Studio system solution cannot be "+action)
}

// List returns a page of solutions within a workspace.
func (s *Service) List(ctx context.Context, p ListParams) ([]*Solution, int, error) {
	if p.WorkspaceID == (uuid.UUID{}) {
		return nil, 0, domerr.New(domerr.CodeInvalidInput, "workspace_id is required")
	}
	if p.Status != "" && !p.Status.Valid() {
		return nil, 0, domerr.New(domerr.CodeInvalidInput, "invalid status filter")
	}
	return s.repo.List(ctx, p)
}

// Update applies a partial update.
func (s *Service) Update(ctx context.Context, id uuid.UUID, in UpdateInput) (*Solution, error) {
	if in.Name != nil {
		if err := ValidateName(*in.Name); err != nil {
			return nil, domerr.New(domerr.CodeInvalidInput, err.Error())
		}
	}
	if in.Metadata != nil {
		if err := ValidateMetadata(*in.Metadata); err != nil {
			return nil, domerr.New(domerr.CodeInvalidInput, err.Error())
		}
	}
	// The system solution's name is managed; a rename is refused. Other edits
	// (description) are harmless and allowed.
	if in.Name != nil {
		sol, err := s.repo.GetByID(ctx, id)
		if err != nil {
			return nil, err
		}
		if sol.IsDefaultGenerative && *in.Name != sol.Name {
			return nil, errSystemSolution("renamed")
		}
	}
	return s.repo.Update(ctx, id, in)
}

// Activate moves a draft solution to active.
func (s *Service) Activate(ctx context.Context, id uuid.UUID) (*Solution, error) {
	return s.transitionFrom(ctx, id, StatusDraft, StatusActive,
		"only draft solutions can be activated")
}

// Deprecate moves an active solution to deprecated.
func (s *Service) Deprecate(ctx context.Context, id uuid.UUID) (*Solution, error) {
	return s.transitionFrom(ctx, id, StatusActive, StatusDeprecated,
		"only active solutions can be deprecated")
}

// Archive moves a deprecated solution to archived.
func (s *Service) Archive(ctx context.Context, id uuid.UUID) (*Solution, error) {
	return s.transitionFrom(ctx, id, StatusDeprecated, StatusArchived,
		"only deprecated solutions can be archived")
}

// Revive moves an archived solution back to draft.
func (s *Service) Revive(ctx context.Context, id uuid.UUID) (*Solution, error) {
	return s.transitionFrom(ctx, id, StatusArchived, StatusDraft,
		"only archived solutions can be revived")
}

// Delete soft-deletes a solution (sets status=archived, deleted_at=now).
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	sol, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if sol.IsDefaultGenerative {
		return errSystemSolution("deleted")
	}
	if sol.Status == StatusArchived {
		// Already archived; just mark deleted.
	}
	return s.repo.Delete(ctx, id)
}

func (s *Service) transitionFrom(
	ctx context.Context,
	id uuid.UUID,
	from, to Status,
	errMsg string,
) (*Solution, error) {
	sol, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	// The system solution stays active — it is a managed container, not a
	// business solution with a lifecycle to move through.
	if sol.IsDefaultGenerative {
		return nil, errSystemSolution("moved through the solution lifecycle")
	}
	if sol.Status != from {
		return nil, domerr.New(domerr.CodeInvalidInput, errMsg)
	}
	return s.repo.UpdateStatus(ctx, id, to)
}
