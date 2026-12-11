package organization

import (
	"context"
	"strings"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// OrgAccessResolver reports which organizations a user may access without the
// platform-wide read:organization permission (self-service /me/organizations,
// P-109 follow-up). Implemented by the rbac module; wired in
// cmd/aiforge/main.go so this module does not import rbac directly.
type OrgAccessResolver interface {
	// MyOrganizationIDs returns the ids of organizations userID holds an
	// organization-scoped role in. isPlatformAdmin is true when the user
	// holds any platform-scoped role, meaning they may access every
	// organization (ids is then nil/unused).
	MyOrganizationIDs(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, bool, error)
}

// SubscriptionInitializer subscribes a newly-created organization to the
// default subscription plan (P-190). Implemented by *subscription.Service
// (EnsureDefault); wired in cmd/aiforge/main.go so this module does not import
// subscription. Idempotent. Note the self-serve registration path creates the
// org inside a transaction and initializes the subscription in that same tx
// (subscription.EnsureDefaultTx), so this port covers only the direct
// admin org-create path.
type SubscriptionInitializer interface {
	EnsureDefault(ctx context.Context, orgID uuid.UUID) error
}

// Service contains the business logic for organizations: input validation,
// lifecycle enforcement, and orchestration of the repository.
type Service struct {
	repo     Repository
	resolver OrgAccessResolver       // optional; set via SetAccessResolver, required for ListMine
	subInit  SubscriptionInitializer // optional; set via SetSubscriptionInitializer
}

// NewService builds a Service backed by the given repository.
func NewService(r Repository) *Service {
	return &Service{repo: r}
}

// SetAccessResolver wires the RBAC-backed org access resolution used by
// ListMine. Required for /me/organizations to work; without it, ListMine
// fails clearly rather than silently returning everything or nothing.
func (s *Service) SetAccessResolver(r OrgAccessResolver) { s.resolver = r }

// SetSubscriptionInitializer wires the default-plan auto-subscribe hook (P-190).
// Optional; when set, Create subscribes the new org to the default plan.
func (s *Service) SetSubscriptionInitializer(i SubscriptionInitializer) { s.subInit = i }

// ListMine returns the page of organizations userID may see: every
// organization when they hold a platform-scoped role, otherwise only the
// organizations they hold an organization-scoped role in (e.g. the org_admin
// scope granted by self-serve registration, P-109). This is what
// /me/organizations uses instead of List, which requires the platform-wide
// read:organization permission a standard user does not have.
func (s *Service) ListMine(ctx context.Context, userID uuid.UUID, p ListParams) ([]*Organization, int, error) {
	if s.resolver == nil {
		return nil, 0, domerr.New(domerr.CodeInternal, "organization access resolution is not configured")
	}
	ids, isPlatformAdmin, err := s.resolver.MyOrganizationIDs(ctx, userID)
	if err != nil {
		return nil, 0, err
	}
	if isPlatformAdmin {
		return s.List(ctx, p)
	}
	return s.repo.ListByIDs(ctx, ids, p)
}

// Create validates input and creates a new organization in the provisioned
// state. Slug uniqueness is enforced by the repository and surfaced as a
// conflict error.
func (s *Service) Create(ctx context.Context, in CreateInput) (*Organization, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return nil, domerr.New(domerr.CodeInvalidInput, "name is required")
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
	o, err := s.repo.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	// Auto-subscribe the new org to the default plan (P-190). Best-effort: a
	// subscription-init failure must not fail org creation (idempotent, and
	// GetOrgSubscription lazily re-ensures it).
	if s.subInit != nil {
		if err := s.subInit.EnsureDefault(ctx, o.ID); err != nil {
			// swallow: logged by the subscription service; org create succeeds
			_ = err
		}
	}
	return o, nil
}

// Get returns the organization with the given id.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Organization, error) {
	return s.repo.GetByID(ctx, id)
}

// List returns a page of organizations matching the given parameters.
func (s *Service) List(ctx context.Context, p ListParams) ([]*Organization, int, error) {
	if p.Status != "" && !p.Status.Valid() {
		return nil, 0, domerr.New(domerr.CodeInvalidInput, "invalid status filter")
	}
	return s.repo.List(ctx, p)
}

// CountByStatus returns the live organization count grouped by status
// (P-193 super-admin overview).
func (s *Service) CountByStatus(ctx context.Context) (map[Status]int, error) {
	return s.repo.CountByStatus(ctx)
}

// Update applies a partial update. Name, if provided, must be non-empty; config,
// if provided, must be a valid JSON object.
func (s *Service) Update(ctx context.Context, id uuid.UUID, in UpdateInput) (*Organization, error) {
	if in.Name != nil {
		if t := strings.TrimSpace(*in.Name); t == "" {
			return nil, domerr.New(domerr.CodeInvalidInput, "name must not be empty")
		} else {
			trimmed := t
			in.Name = &trimmed
		}
	}
	if in.Config != nil {
		if err := ValidateConfig(*in.Config); err != nil {
			return nil, domerr.New(domerr.CodeInvalidInput, err.Error())
		}
	}
	return s.repo.Update(ctx, id, in)
}

// Activate moves a provisioned organization to the active state.
func (s *Service) Activate(ctx context.Context, id uuid.UUID) (*Organization, error) {
	return s.transitionFrom(ctx, id, StatusProvisioned, StatusActive,
		"only provisioned organizations can be activated")
}

// Suspend moves an active organization to the suspended state.
func (s *Service) Suspend(ctx context.Context, id uuid.UUID) (*Organization, error) {
	return s.transitionFrom(ctx, id, StatusActive, StatusSuspended,
		"only active organizations can be suspended")
}

// Reactivate moves a suspended organization back to the active state.
func (s *Service) Reactivate(ctx context.Context, id uuid.UUID) (*Organization, error) {
	return s.transitionFrom(ctx, id, StatusSuspended, StatusActive,
		"only suspended organizations can be reactivated")
}

// Delete soft-deletes an organization. Any non-deleted state may transition to
// deleted.
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	o, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if !o.Status.CanTransitionTo(StatusDeleted) {
		return domerr.New(domerr.CodeInvalidInput,
			"cannot delete organization in status "+string(o.Status))
	}
	return s.repo.Delete(ctx, id)
}

// transitionFrom enforces that the organization is currently in the required
// source state before applying the target. This makes each lifecycle endpoint
// unambiguous (e.g. reactivate only from suspended, activate only from
// provisioned) rather than relying on the target state alone.
func (s *Service) transitionFrom(
	ctx context.Context,
	id uuid.UUID,
	from, to Status,
	errMsg string,
) (*Organization, error) {
	o, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if o.Status != from {
		return nil, domerr.New(domerr.CodeInvalidInput, errMsg)
	}
	return s.repo.UpdateStatus(ctx, id, to)
}
