package deployment

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/model_registry"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// fakeRepo is an in-memory Repository for unit tests.
type fakeRepo struct {
	items     map[uuid.UUID]*Deployment
	createErr error
}

func newFakeRepo() *fakeRepo { return &fakeRepo{items: map[uuid.UUID]*Deployment{}} }

func (r *fakeRepo) Create(ctx context.Context, in createRecord) (*Deployment, error) {
	if r.createErr != nil {
		return nil, r.createErr
	}
	d := &Deployment{
		ID:             uuid.New(),
		WorkspaceID:    in.WorkspaceID,
		CapabilityID:   in.CapabilityID,
		ModelVersionID: in.ModelVersionID,
		Environment:    in.Environment,
		Status:         in.Status,
		Endpoint:       in.Endpoint,
		RuntimeConfig:  in.RuntimeConfig,
		CreatedBy:      in.CreatedBy,
	}
	r.items[d.ID] = d
	return d, nil
}

func (r *fakeRepo) GetByID(ctx context.Context, id uuid.UUID) (*Deployment, error) {
	d, ok := r.items[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "deployment not found")
	}
	cp := *d
	return &cp, nil
}

func (r *fakeRepo) List(ctx context.Context, p ListParams) ([]*Deployment, int, error) {
	var out []*Deployment
	for _, d := range r.items {
		out = append(out, d)
	}
	return out, len(out), nil
}

func (r *fakeRepo) ListByStatus(ctx context.Context, status Status) ([]*Deployment, error) {
	var out []*Deployment
	for _, d := range r.items {
		if d.Status == status {
			cp := *d
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (r *fakeRepo) UpdateStatus(ctx context.Context, id uuid.UUID, status Status) (*Deployment, error) {
	d, ok := r.items[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "deployment not found")
	}
	d.Status = status
	cp := *d
	return &cp, nil
}

func (r *fakeRepo) Delete(ctx context.Context, id uuid.UUID) error {
	if _, ok := r.items[id]; !ok {
		return domerr.New(domerr.CodeNotFound, "deployment not found")
	}
	delete(r.items, id)
	return nil
}

// fakeProvisioner records lifecycle calls and can be told to fail Start.
type fakeProvisioner struct {
	startErr error
	started  int
	stopped  int
	healthUp bool
}

func (p *fakeProvisioner) Start(ctx context.Context, d *Deployment, spec ProvisionSpec) (RuntimeInfo, error) {
	if p.startErr != nil {
		return RuntimeInfo{}, p.startErr
	}
	p.started++
	p.healthUp = true
	return RuntimeInfo{}, nil
}

func (p *fakeProvisioner) Stop(ctx context.Context, d *Deployment) error {
	p.stopped++
	p.healthUp = false
	return nil
}

func (p *fakeProvisioner) Health(ctx context.Context, d *Deployment) (Health, error) {
	if p.healthUp {
		return Health{Healthy: true, Status: "ok"}, nil
	}
	return Health{Healthy: false, Status: "unavailable"}, nil
}

// fakeModels returns a fixed model for any id.
type fakeModels struct {
	model *model_registry.Model
	err   error
}

func (m *fakeModels) Get(ctx context.Context, id uuid.UUID) (*model_registry.Model, error) {
	if m.err != nil {
		return nil, m.err
	}
	return m.model, nil
}

func prodModel() *model_registry.Model {
	return &model_registry.Model{
		ID:          uuid.New(),
		WorkspaceID: uuid.New(),
		Stage:       model_registry.StageProduction,
		Algorithm:   "logreg",
		ArtifactRef: "models/ws/job/artifact.bin",
	}
}

func newSvc(t *testing.T, repo Repository, prov Provisioner, models ModelSource) *Service {
	t.Helper()
	s := NewService(repo, prov)
	if models != nil {
		s.SetModelSource(models)
	}
	return s
}

func TestCreate_ProvisionsToRunning(t *testing.T) {
	repo := newFakeRepo()
	prov := &fakeProvisioner{}
	m := prodModel()
	svc := newSvc(t, repo, prov, &fakeModels{model: m})

	d, err := svc.Create(context.Background(), CreateInput{
		CapabilityID:   uuid.New(),
		ModelVersionID: m.ID,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if d.Status != StatusRunning {
		t.Fatalf("status = %s, want running", d.Status)
	}
	if d.WorkspaceID != m.WorkspaceID {
		t.Fatalf("workspace not derived from model")
	}
	if d.Endpoint == "" {
		t.Fatalf("endpoint not set")
	}
	if prov.started != 1 {
		t.Fatalf("provisioner Start called %d times, want 1", prov.started)
	}

	h, err := svc.Health(context.Background(), d.ID)
	if err != nil {
		t.Fatalf("Health: %v", err)
	}
	if !h.Healthy {
		t.Fatalf("health = %+v, want healthy", h)
	}
}

func TestCreate_RejectsNonProductionModel(t *testing.T) {
	m := prodModel()
	m.Stage = model_registry.StageStaging
	svc := newSvc(t, newFakeRepo(), &fakeProvisioner{}, &fakeModels{model: m})

	_, err := svc.Create(context.Background(), CreateInput{
		CapabilityID:   uuid.New(),
		ModelVersionID: m.ID,
	})
	if err == nil {
		t.Fatal("expected error for staging model")
	}
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeInvalidInput {
		t.Fatalf("err = %v, want invalid_input", err)
	}
}

func TestCreate_RejectsNonProductionEnv(t *testing.T) {
	m := prodModel()
	svc := newSvc(t, newFakeRepo(), &fakeProvisioner{}, &fakeModels{model: m})

	_, err := svc.Create(context.Background(), CreateInput{
		CapabilityID:   uuid.New(),
		ModelVersionID: m.ID,
		Environment:    EnvStaging,
	})
	if err == nil {
		t.Fatal("expected error for staging environment")
	}
}

func TestCreate_ProvisionFailureMarksFailed(t *testing.T) {
	repo := newFakeRepo()
	prov := &fakeProvisioner{startErr: errors.New("artifact missing")}
	m := prodModel()
	svc := newSvc(t, repo, prov, &fakeModels{model: m})

	_, err := svc.Create(context.Background(), CreateInput{
		CapabilityID:   uuid.New(),
		ModelVersionID: m.ID,
	})
	if err == nil {
		t.Fatal("expected provisioning error")
	}
	// The record persists in the failed state for retry via Start.
	var found *Deployment
	for _, d := range repo.items {
		found = d
	}
	if found == nil {
		t.Fatal("deployment record not persisted")
	}
	if found.Status != StatusFailed {
		t.Fatalf("status = %s, want failed", found.Status)
	}
}

func TestStopThenStart(t *testing.T) {
	repo := newFakeRepo()
	prov := &fakeProvisioner{}
	m := prodModel()
	svc := newSvc(t, repo, prov, &fakeModels{model: m})

	d, err := svc.Create(context.Background(), CreateInput{CapabilityID: uuid.New(), ModelVersionID: m.ID})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	stopped, err := svc.Stop(context.Background(), d.ID)
	if err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if stopped.Status != StatusStopped {
		t.Fatalf("status = %s, want stopped", stopped.Status)
	}
	if prov.stopped != 1 {
		t.Fatalf("Stop called %d times, want 1", prov.stopped)
	}

	restarted, err := svc.Start(context.Background(), d.ID)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if restarted.Status != StatusRunning {
		t.Fatalf("status = %s, want running", restarted.Status)
	}
}

func TestDelete_StopsAndRemoves(t *testing.T) {
	repo := newFakeRepo()
	prov := &fakeProvisioner{}
	m := prodModel()
	svc := newSvc(t, repo, prov, &fakeModels{model: m})

	d, err := svc.Create(context.Background(), CreateInput{CapabilityID: uuid.New(), ModelVersionID: m.ID})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := svc.Delete(context.Background(), d.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if prov.stopped != 1 {
		t.Fatalf("Stop called %d times, want 1", prov.stopped)
	}
	if _, err := svc.Get(context.Background(), d.ID); err == nil {
		t.Fatal("expected not found after delete")
	}
}

func TestLocalProvisioner_ArtifactCheck(t *testing.T) {
	prov := NewLocalProvisioner(fakeChecker{exists: false})
	d := &Deployment{ID: uuid.New()}
	_, err := prov.Start(context.Background(), d, ProvisionSpec{ArtifactRef: "missing.bin"})
	if err == nil {
		t.Fatal("expected error when artifact missing")
	}

	prov = NewLocalProvisioner(fakeChecker{exists: true})
	if _, err := prov.Start(context.Background(), d, ProvisionSpec{ArtifactRef: "present.bin"}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	h, _ := prov.Health(context.Background(), d)
	if !h.Healthy {
		t.Fatal("want healthy after start")
	}
	_ = prov.Stop(context.Background(), d)
	h, _ = prov.Health(context.Background(), d)
	if h.Healthy {
		t.Fatal("want unhealthy after stop")
	}
}

type fakeChecker struct{ exists bool }

func (c fakeChecker) Exists(ctx context.Context, key string) (bool, error) { return c.exists, nil }

// fakeRouter records prediction route registration calls.
type fakeRouter struct {
	registered   map[uuid.UUID]string
	deregistered int
	registerErr  error
}

func newFakeRouter() *fakeRouter { return &fakeRouter{registered: map[uuid.UUID]string{}} }

func (r *fakeRouter) Register(ctx context.Context, capabilityID, deploymentID uuid.UUID, endpoint, artifactRef string) error {
	if r.registerErr != nil {
		return r.registerErr
	}
	r.registered[capabilityID] = endpoint
	return nil
}

func (r *fakeRouter) Deregister(ctx context.Context, capabilityID uuid.UUID) error {
	delete(r.registered, capabilityID)
	r.deregistered++
	return nil
}

func TestCreate_RegistersRoute(t *testing.T) {
	prov := &fakeProvisioner{}
	m := prodModel()
	svc := newSvc(t, newFakeRepo(), prov, &fakeModels{model: m})
	router := newFakeRouter()
	svc.SetRouter(router)
	capID := uuid.New()

	d, err := svc.Create(context.Background(), CreateInput{CapabilityID: capID, ModelVersionID: m.ID})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if got := router.registered[capID]; got != d.Endpoint {
		t.Fatalf("route endpoint = %q, want %q", got, d.Endpoint)
	}

	if _, err := svc.Stop(context.Background(), d.ID); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if _, ok := router.registered[capID]; ok {
		t.Fatal("route not deregistered on stop")
	}
}

func TestCreate_RouteRegisterFailureMarksFailed(t *testing.T) {
	repo := newFakeRepo()
	prov := &fakeProvisioner{}
	m := prodModel()
	svc := newSvc(t, repo, prov, &fakeModels{model: m})
	router := newFakeRouter()
	router.registerErr = errors.New("capability gone")
	svc.SetRouter(router)

	_, err := svc.Create(context.Background(), CreateInput{CapabilityID: uuid.New(), ModelVersionID: m.ID})
	if err == nil {
		t.Fatal("expected route registration error")
	}
	var found *Deployment
	for _, d := range repo.items {
		found = d
	}
	if found == nil || found.Status != StatusFailed {
		t.Fatalf("deployment status = %v, want failed", found)
	}
}
