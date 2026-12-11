package deployment

import (
	"context"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	"github.com/aiforge/aiforge/internal/modules/model_registry"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// ModelSource resolves the model version a deployment serves. Implemented by
// *model_registry.Service; kept as an interface so the service can be tested
// with a fake and to avoid coupling to the concrete type.
type ModelSource interface {
	Get(ctx context.Context, id uuid.UUID) (*model_registry.Model, error)
}

// CapabilitySource resolves the capability a deployment is bound to.
// Implemented by *ai_capability.Service.
type CapabilitySource interface {
	Get(ctx context.Context, id uuid.UUID) (*ai_capability.Capability, error)
}

// RouteRegistrar registers and removes the generated prediction route for a
// deployed capability (P-061). Implemented by *prediction.Service. A route is
// registered when a deployment becomes running and removed when it stops or is
// deleted, so only live deployments expose an endpoint.
type RouteRegistrar interface {
	Register(ctx context.Context, capabilityID, deploymentID uuid.UUID, endpoint, artifactRef string) error
	Deregister(ctx context.Context, capabilityID uuid.UUID) error
}

// Service contains the business logic for deployments.
type Service struct {
	repo        Repository
	provisioner Provisioner
	models      ModelSource
	caps        CapabilitySource
	router      RouteRegistrar
	featureSets FeatureSetVersionSource
}

// NewService builds a Service. When provisioner is nil a LocalProvisioner with
// no artifact check is used so the lifecycle can be exercised without storage.
func NewService(r Repository, p Provisioner) *Service {
	if p == nil {
		p = NewLocalProvisioner(nil)
	}
	return &Service{repo: r, provisioner: p}
}

// SetModelSource wires the model version lookup used to validate the target and
// resolve its artifact for provisioning.
func (s *Service) SetModelSource(m ModelSource) { s.models = m }

// SetCapabilitySource wires the capability lookup used to validate the target.
func (s *Service) SetCapabilitySource(c CapabilitySource) { s.caps = c }

// SetRouter wires the prediction route registrar (P-061). When nil, no route
// is registered and the deployment still tracks its runtime lifecycle.
func (s *Service) SetRouter(r RouteRegistrar) { s.router = r }

// Create validates the target, provisions the runtime, and returns the running
// deployment. The model version must be in the production stage (docs/14: the
// deployment service never serves unpublished models). Provisioning failures
// leave the record in the failed state so it can be retried via Start.
func (s *Service) Create(ctx context.Context, in CreateInput) (*Deployment, error) {
	if in.CapabilityID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "capability_id is required")
	}
	if in.ModelVersionID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "model_version_id is required")
	}
	env := in.Environment
	if env == "" {
		env = EnvProduction
	}
	if env != EnvProduction {
		return nil, domerr.New(domerr.CodeInvalidInput, "only the production environment is supported")
	}
	if s.models == nil {
		return nil, domerr.New(domerr.CodeInternal, "model lookup not configured")
	}
	m, err := s.models.Get(ctx, in.ModelVersionID)
	if err != nil {
		return nil, err
	}
	if m.Stage != model_registry.StageProduction {
		return nil, domerr.New(domerr.CodeInvalidInput,
			"only production models can be deployed (current stage: "+string(m.Stage)+"); publish first")
	}
	if s.caps != nil {
		if _, err := s.caps.Get(ctx, in.CapabilityID); err != nil {
			return nil, err
		}
	}
	rec := createRecord{
		WorkspaceID:    m.WorkspaceID,
		CapabilityID:   in.CapabilityID,
		ModelVersionID: in.ModelVersionID,
		Environment:    env,
		Status:         StatusCreated,
		Endpoint:       endpointFor(in.CapabilityID),
		RuntimeConfig:  in.RuntimeConfig,
		CreatedBy:      in.CreatedBy,
	}
	d, err := s.repo.Create(ctx, rec)
	if err != nil {
		return nil, err
	}
	return s.start(ctx, d, m)
}

// start provisions the runtime for d, transitioning created/stopped/failed →
// starting → running, or → failed on a provisioning error.
func (s *Service) start(ctx context.Context, d *Deployment, m *model_registry.Model) (*Deployment, error) {
	if _, err := s.repo.UpdateStatus(ctx, d.ID, StatusStarting); err != nil {
		return nil, err
	}
	// Refuse to serve a capability whose contract cannot supply its model's
	// derived features (P-089). Checked before provisioning: a deployment that
	// can never be correct should not get as far as bringing a runtime up.
	if err := s.crossCheckContract(ctx, d.CapabilityID, m.FeatureSetVersionID); err != nil {
		if _, uerr := s.repo.UpdateStatus(ctx, d.ID, StatusFailed); uerr != nil {
			return nil, uerr
		}
		return nil, err
	}
	spec := ProvisionSpec{ArtifactRef: m.ArtifactRef, Algorithm: m.Algorithm}
	if _, err := s.provisioner.Start(ctx, d, spec); err != nil {
		if _, uerr := s.repo.UpdateStatus(ctx, d.ID, StatusFailed); uerr != nil {
			return nil, uerr
		}
		return nil, err
	}
	// Register the generated prediction route before marking running so the
	// invariant holds: a running deployment always has a live endpoint.
	if s.router != nil {
		if err := s.router.Register(ctx, d.CapabilityID, d.ID, d.Endpoint, m.ArtifactRef); err != nil {
			_ = s.provisioner.Stop(ctx, d)
			if _, uerr := s.repo.UpdateStatus(ctx, d.ID, StatusFailed); uerr != nil {
				return nil, uerr
			}
			return nil, err
		}
	}
	return s.repo.UpdateStatus(ctx, d.ID, StatusRunning)
}

// Start (re)provisions a deployment that is not currently running, e.g. after a
// Stop or a failed Create.
func (s *Service) Start(ctx context.Context, id uuid.UUID) (*Deployment, error) {
	d, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if d.Status == StatusRunning {
		return d, nil
	}
	if s.models == nil {
		return nil, domerr.New(domerr.CodeInternal, "model lookup not configured")
	}
	m, err := s.models.Get(ctx, d.ModelVersionID)
	if err != nil {
		return nil, err
	}
	return s.start(ctx, d, m)
}

// Stop terminates the runtime and marks the deployment stopped. It is a no-op
// for an already-stopped deployment.
func (s *Service) Stop(ctx context.Context, id uuid.UUID) (*Deployment, error) {
	d, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := s.provisioner.Stop(ctx, d); err != nil {
		return nil, err
	}
	if s.router != nil {
		_ = s.router.Deregister(ctx, d.CapabilityID)
	}
	return s.repo.UpdateStatus(ctx, id, StatusStopped)
}

// Delete stops the runtime and removes the deployment, freeing the
// capability/environment slot.
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	d, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if err := s.provisioner.Stop(ctx, d); err != nil {
		return err
	}
	if s.router != nil {
		_ = s.router.Deregister(ctx, d.CapabilityID)
	}
	return s.repo.Delete(ctx, id)
}

// Health returns the runtime health of a deployment.
func (s *Service) Health(ctx context.Context, id uuid.UUID) (Health, error) {
	d, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return Health{}, err
	}
	return s.provisioner.Health(ctx, d)
}

// Get returns the deployment with the given id.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Deployment, error) {
	return s.repo.GetByID(ctx, id)
}

// List returns a page of deployments matching the filters.
func (s *Service) List(ctx context.Context, p ListParams) ([]*Deployment, int, error) {
	if p.WorkspaceID == (uuid.UUID{}) && p.CapabilityID == (uuid.UUID{}) {
		return nil, 0, domerr.New(domerr.CodeInvalidInput, "workspace_id or capability_id is required")
	}
	return s.repo.List(ctx, p)
}

// ListRunning returns every running deployment across all workspaces. It backs
// platform-wide background sweeps (the P-082 drift scheduler) and is not
// exposed over HTTP: it deliberately crosses the tenant scoping every
// caller-facing list enforces.
func (s *Service) ListRunning(ctx context.Context) ([]*Deployment, error) {
	return s.repo.ListByStatus(ctx, StatusRunning)
}

// endpointFor builds the stable inference endpoint path for a capability. The
// endpoint stays constant across model version swaps (docs/14).
func endpointFor(capabilityID uuid.UUID) string {
	return "/api/v1/predict/" + capabilityID.String()
}
