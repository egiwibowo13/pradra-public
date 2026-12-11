package ai_capability

import (
	"context"
	"fmt"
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

// OrgResolver maps a solution to its owning org so the (per-solution) capability
// quota can resolve the plan to enforce. Satisfied by an adapter in main
// (solution→workspace→org).
type OrgResolver interface {
	OrgOfSolution(ctx context.Context, solutionID uuid.UUID) (uuid.UUID, error)
}

// The lifecycle stage a capability displays is DERIVED from real work via these
// optional lookups, never set by a button — that is the whole point (P-198):
// you don't "mark" a capability trained, you train a model and it becomes
// trained. All optional; a nil lookup means that signal is simply not observed
// (the stage stops climbing there). Satisfied by adapters in main
// (capability_binding, deployment, monitoring) purely by method shape, so this
// module imports none of them.
type ModelBindingLookup interface {
	// HasBoundModel reports whether a model has been trained + bound to the
	// capability (→ Trained).
	HasBoundModel(ctx context.Context, capabilityID uuid.UUID) (bool, error)
}
type DeploymentLookup interface {
	// HasRunningDeployment reports whether the capability has a running
	// inference endpoint (→ Deployed).
	HasRunningDeployment(ctx context.Context, capabilityID uuid.UUID) (bool, error)
}
type MonitoringLookup interface {
	// HasMonitoring reports whether the capability's deployment is being
	// observed — drift/quality runs recorded (→ Monitored).
	HasMonitoring(ctx context.Context, capabilityID uuid.UUID) (bool, error)
}

// Service contains the business logic for AI capabilities.
type Service struct {
	repo      Repository
	solutions SolutionResolver
	quota     QuotaGuard  // optional
	orgs      OrgResolver // optional; required for quota enforcement
	// Optional lifecycle-stage signals (P-198). Nil = not observed.
	bindings    ModelBindingLookup
	deployments DeploymentLookup
	monitoring  MonitoringLookup
}

// NewService builds a Service backed by the given repository.
func NewService(r Repository) *Service {
	return &Service{repo: r}
}

// SetQuotaGuard wires the subscription entitlement check (P-190). Optional.
func (s *Service) SetQuotaGuard(q QuotaGuard) { s.quota = q }

// SetOrgResolver wires solution→org resolution used by the quota check.
func (s *Service) SetOrgResolver(o OrgResolver) { s.orgs = o }

// SetStageSignals wires the derived-lifecycle lookups (P-198). Any may be nil.
func (s *Service) SetStageSignals(b ModelBindingLookup, d DeploymentLookup, m MonitoringLookup) {
	s.bindings, s.deployments, s.monitoring = b, d, m
}

// Create validates input (name, type, contracts) and creates a capability.
func (s *Service) Create(ctx context.Context, in CreateInput) (*Capability, error) {
	in.Name = strings.TrimSpace(in.Name)
	if err := ValidateName(in.Name); err != nil {
		return nil, domerr.New(domerr.CodeInvalidInput, err.Error())
	}
	if in.SolutionID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "solution_id is required")
	}
	if !in.Type.Valid() {
		return nil, domerr.New(domerr.CodeInvalidInput, "invalid capability type")
	}
	if err := ValidateContract(in.InputSchema, "inputs"); err != nil {
		return nil, domerr.New(domerr.CodeInvalidInput, err.Error())
	}
	if details := ValidateInputTypes(in.InputSchema); len(details) > 0 {
		return nil, domerr.NewWithDetails(domerr.CodeInvalidInput, "invalid input contract", details...)
	}
	if err := ValidateContract(in.OutputSchema, "outputs"); err != nil {
		return nil, domerr.New(domerr.CodeInvalidInput, err.Error())
	}
	if in.InputSchema == nil {
		in.InputSchema = map[string]any{}
	}
	if in.OutputSchema == nil {
		in.OutputSchema = map[string]any{}
	}
	if err := s.enforceCapabilityQuota(ctx, in.SolutionID); err != nil {
		return nil, err
	}
	return s.repo.Create(ctx, in)
}

// enforceCapabilityQuota blocks creating a capability beyond the org's plan
// limit (P-190, max_capabilities_per_solution — scoped per solution). No-op when
// the guard/resolver aren't wired.
func (s *Service) enforceCapabilityQuota(ctx context.Context, solutionID uuid.UUID) error {
	if s.quota == nil || s.orgs == nil {
		return nil
	}
	orgID, err := s.orgs.OrgOfSolution(ctx, solutionID)
	if err != nil {
		return err
	}
	current, err := s.repo.CountBySolution(ctx, solutionID)
	if err != nil {
		return err
	}
	return s.quota.Check(ctx, orgID, "max_capabilities_per_solution", current)
}

// Get returns the capability with the given id.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Capability, error) {
	return s.repo.GetByID(ctx, id)
}

// WorkspaceOf resolves the workspace a capability belongs to (via its solution).
// Used to enforce the tenant boundary on cross-module bindings (e.g. a RAG
// retrieval binding, P-143).
func (s *Service) WorkspaceOf(ctx context.Context, id uuid.UUID) (uuid.UUID, error) {
	return s.repo.WorkspaceOf(ctx, id)
}

// List returns the capabilities within a solution.
func (s *Service) List(ctx context.Context, p ListParams) ([]*Capability, int, error) {
	if p.SolutionID == (uuid.UUID{}) {
		return nil, 0, domerr.New(domerr.CodeInvalidInput, "solution_id is required")
	}
	return s.repo.ListBySolution(ctx, p)
}

// Update applies a partial update and validates any new contracts.
func (s *Service) Update(ctx context.Context, id uuid.UUID, in UpdateInput) (*Capability, error) {
	if in.Name != nil {
		if err := ValidateName(*in.Name); err != nil {
			return nil, domerr.New(domerr.CodeInvalidInput, err.Error())
		}
	}
	if in.InputSchema != nil {
		if err := ValidateContract(*in.InputSchema, "inputs"); err != nil {
			return nil, domerr.New(domerr.CodeInvalidInput, err.Error())
		}
		if details := ValidateInputTypes(*in.InputSchema); len(details) > 0 {
			return nil, domerr.NewWithDetails(domerr.CodeInvalidInput, "invalid input contract", details...)
		}
	}
	if in.OutputSchema != nil {
		if err := ValidateContract(*in.OutputSchema, "outputs"); err != nil {
			return nil, domerr.New(domerr.CodeInvalidInput, err.Error())
		}
	}
	if in.AcceptanceCriteria != nil {
		if err := in.AcceptanceCriteria.Validate(); err != nil {
			return nil, domerr.New(domerr.CodeInvalidInput, err.Error())
		}
	}
	return s.repo.Update(ctx, id, in)
}

// EffectiveStatus derives the capability's true lifecycle stage from real work
// rather than a manually-set field: a defined input contract makes it Configured,
// a bound model Trained, a running deployment Deployed, monitoring activity
// Monitored. Each stage requires the previous, so the stepper marks everything
// below the top observed signal as done. A stored `retired` decision overrides
// the derivation. A lookup error is treated as "not observed" (the stage simply
// does not climb past it) so a transient dependency failure never crashes the
// page.
func (s *Service) EffectiveStatus(ctx context.Context, c *Capability) Status {
	if c.Status == StatusRetired {
		return StatusRetired
	}
	stage := StatusDraft
	// Configured = the contract is complete: both input and output are declared.
	// Acceptance criteria are the publish gate (P-051), optional by design, and
	// deliberately NOT part of being configured.
	if len(InputFields(c.InputSchema)) > 0 && len(OutputFields(c.OutputSchema)) > 0 {
		stage = StatusConfigured
	}
	if s.bindings != nil {
		if ok, err := s.bindings.HasBoundModel(ctx, c.ID); err == nil && ok {
			stage = StatusTrained
		}
	}
	if s.deployments != nil {
		if ok, err := s.deployments.HasRunningDeployment(ctx, c.ID); err == nil && ok {
			stage = StatusDeployed
		}
	}
	if s.monitoring != nil {
		if ok, err := s.monitoring.HasMonitoring(ctx, c.ID); err == nil && ok {
			stage = StatusMonitored
		}
	}
	return stage
}

// GetWithStage returns the capability with its Status replaced by the derived
// lifecycle stage (P-198). Used by the detail endpoint; Get stays pure for
// callers that only need the stored row.
func (s *Service) GetWithStage(ctx context.Context, id uuid.UUID) (*Capability, error) {
	c, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	c.Status = s.EffectiveStatus(ctx, c)
	return c, nil
}

// Transition handles the only deliberate lifecycle decisions a user makes:
// retiring a live capability, or reinstating a retired one. The forward stages
// (configured/trained/deployed/monitored) are DERIVED from real work (see
// EffectiveStatus) and cannot be set by hand — attempting to is refused 422.
func (s *Service) Transition(ctx context.Context, id uuid.UUID, to Status) (*Capability, error) {
	c, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	switch to {
	case StatusRetired:
		if c.Status == StatusRetired {
			return c, nil // idempotent
		}
		return s.repo.UpdateStatus(ctx, id, StatusRetired)
	case StatusDraft:
		// Reinstate: clear the retired flag; the real stage re-derives on read.
		if c.Status != StatusRetired {
			return nil, domerr.New(domerr.CodeInvalidInput,
				"only a retired capability can be reinstated")
		}
		return s.repo.UpdateStatus(ctx, id, StatusDraft)
	default:
		return nil, domerr.New(domerr.CodeInvalidInput,
			fmt.Sprintf("capability stage %q is derived from training, deployment and monitoring "+
				"activity and cannot be set manually — do the work in the respective area", to))
	}
}

// Delete soft-deletes a capability.
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	return s.repo.Delete(ctx, id)
}
