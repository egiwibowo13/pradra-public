package model_registry

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/experiment"
	"github.com/aiforge/aiforge/internal/modules/feature_engineering"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

type fakeRepo struct {
	items      map[uuid.UUID]*Model
	next       map[string]int // "workspace/name" -> next version
	promotions []*Promotion
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{items: map[uuid.UUID]*Model{}, next: map[string]int{}}
}

func (f *fakeRepo) Create(ctx context.Context, in RegisterCandidateInput) (*Model, error) {
	key := in.WorkspaceID.String() + "/" + in.Name
	v := f.next[key] + 1
	f.next[key] = v
	m := &Model{
		ID: uuid.New(), WorkspaceID: in.WorkspaceID, Name: in.Name, Version: v,
		Stage: StageCandidate, ExperimentID: in.ExperimentID, FeatureSetVersionID: in.FeatureSetVersionID,
		Algorithm: in.Algorithm, ArtifactRef: in.ArtifactRef, CreatedBy: in.CreatedBy,
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	f.items[m.ID] = m
	return m, nil
}

func (f *fakeRepo) GetByID(ctx context.Context, id uuid.UUID) (*Model, error) {
	m, ok := f.items[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "model not found")
	}
	cp := *m
	return &cp, nil
}

func (f *fakeRepo) List(ctx context.Context, p ListParams) ([]*Model, int, error) {
	var all []*Model
	for _, m := range f.items {
		if p.WorkspaceID != (uuid.UUID{}) && m.WorkspaceID != p.WorkspaceID {
			continue
		}
		if p.Name != "" && m.Name != p.Name {
			continue
		}
		if p.Stage != "" && m.Stage != p.Stage {
			continue
		}
		if p.Algorithm != "" && m.Algorithm != p.Algorithm {
			continue
		}
		cp := *m
		all = append(all, &cp)
	}
	total := len(all)
	p.Normalize()
	start := p.Offset()
	if start > total {
		start = total
	}
	end := start + p.PageSize
	if end > total {
		end = total
	}
	return all[start:end], total, nil
}

type fakeExperimentGetter struct {
	items map[uuid.UUID]*experiment.Experiment
}

func (f *fakeExperimentGetter) Get(ctx context.Context, id uuid.UUID) (*experiment.Experiment, error) {
	e, ok := f.items[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "experiment not found")
	}
	return e, nil
}

func (f *fakeExperimentGetter) add(e *experiment.Experiment) { f.items[e.ID] = e }

type fakeFSVGetter struct {
	items map[uuid.UUID]*feature_engineering.FeatureSetVersion
}

func (f *fakeFSVGetter) GetVersion(ctx context.Context, id uuid.UUID) (*feature_engineering.FeatureSetVersion, error) {
	v, ok := f.items[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "feature set version not found")
	}
	return v, nil
}

func succeededExperiment(ws uuid.UUID) *experiment.Experiment {
	return &experiment.Experiment{
		ID: uuid.New(), WorkspaceID: ws, JobID: uuid.New(), FeatureSetVersionID: uuid.New(),
		Algorithm: "rf", Status: experiment.StatusSucceeded, ArtifactRef: "models/x/y.bin",
	}
}

func TestRegisterCandidate(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	exps := &fakeExperimentGetter{items: map[uuid.UUID]*experiment.Experiment{}}
	svc.SetExperimentGetter(exps)
	ws := uuid.New()
	exp := succeededExperiment(ws)
	exps.add(exp)

	m, err := svc.RegisterCandidate(ctx, RegisterCandidateInput{WorkspaceID: ws, Name: "churn-model", ExperimentID: exp.ID})
	if err != nil {
		t.Fatalf("RegisterCandidate: %v", err)
	}
	if m.Version != 1 {
		t.Errorf("version = %d, want 1", m.Version)
	}
	if m.Stage != StageCandidate {
		t.Errorf("stage = %q, want candidate", m.Stage)
	}
	if m.Algorithm != "rf" || m.ArtifactRef != "models/x/y.bin" || m.FeatureSetVersionID != exp.FeatureSetVersionID {
		t.Errorf("lineage fields not copied from experiment: %+v", m)
	}

	exp2 := succeededExperiment(ws)
	exps.add(exp2)
	m2, err := svc.RegisterCandidate(ctx, RegisterCandidateInput{WorkspaceID: ws, Name: "churn-model", ExperimentID: exp2.ID})
	if err != nil {
		t.Fatalf("second RegisterCandidate: %v", err)
	}
	if m2.Version != 2 {
		t.Errorf("version = %d, want 2 (auto-increment per workspace+name)", m2.Version)
	}
}

func TestRegisterCandidateRequiresSucceeded(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	exps := &fakeExperimentGetter{items: map[uuid.UUID]*experiment.Experiment{}}
	svc.SetExperimentGetter(exps)
	ws := uuid.New()
	exp := succeededExperiment(ws)
	exp.Status = experiment.StatusRunning
	exps.add(exp)

	_, err := svc.RegisterCandidate(ctx, RegisterCandidateInput{WorkspaceID: ws, Name: "m", ExperimentID: exp.ID})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeInvalidInput {
		t.Fatalf("expected invalid_input for non-succeeded experiment, got %v", err)
	}
}

func TestRegisterCandidateWorkspaceMismatch(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	exps := &fakeExperimentGetter{items: map[uuid.UUID]*experiment.Experiment{}}
	svc.SetExperimentGetter(exps)
	exp := succeededExperiment(uuid.New())
	exps.add(exp)

	_, err := svc.RegisterCandidate(ctx, RegisterCandidateInput{WorkspaceID: uuid.New(), Name: "m", ExperimentID: exp.ID})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeInvalidInput {
		t.Fatalf("expected invalid_input for workspace mismatch, got %v", err)
	}
}

func TestRegisterCandidateValidation(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	svc.SetExperimentGetter(&fakeExperimentGetter{items: map[uuid.UUID]*experiment.Experiment{}})
	if _, err := svc.RegisterCandidate(ctx, RegisterCandidateInput{Name: "m", ExperimentID: uuid.New()}); err == nil {
		t.Fatal("expected error for missing workspace")
	}
	if _, err := svc.RegisterCandidate(ctx, RegisterCandidateInput{WorkspaceID: uuid.New(), ExperimentID: uuid.New()}); err == nil {
		t.Fatal("expected error for missing name")
	}
	if _, err := svc.RegisterCandidate(ctx, RegisterCandidateInput{WorkspaceID: uuid.New(), Name: "m"}); err == nil {
		t.Fatal("expected error for missing experiment_id")
	}
}

func TestGetNotFound(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	_, err := svc.Get(ctx, uuid.New())
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("expected not-found, got %v", err)
	}
}

func TestListRequiresWorkspace(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	if _, _, err := svc.List(ctx, ListParams{}); err == nil {
		t.Fatal("expected error when workspace missing")
	}
}

func TestListFilters(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	exps := &fakeExperimentGetter{items: map[uuid.UUID]*experiment.Experiment{}}
	svc.SetExperimentGetter(exps)
	ws := uuid.New()
	for _, name := range []string{"a", "a", "b"} {
		exp := succeededExperiment(ws)
		exps.add(exp)
		if _, err := svc.RegisterCandidate(ctx, RegisterCandidateInput{WorkspaceID: ws, Name: name, ExperimentID: exp.ID}); err != nil {
			t.Fatalf("register: %v", err)
		}
	}
	_, total, err := svc.List(ctx, ListParams{WorkspaceID: ws, Page: 1, PageSize: 100})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if total != 3 {
		t.Fatalf("total=%d, want 3", total)
	}
	_, total, _ = svc.List(ctx, ListParams{WorkspaceID: ws, Name: "b"})
	if total != 1 {
		t.Errorf("name filter total=%d, want 1", total)
	}
}

func TestLineage(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	exps := &fakeExperimentGetter{items: map[uuid.UUID]*experiment.Experiment{}}
	fsvs := &fakeFSVGetter{items: map[uuid.UUID]*feature_engineering.FeatureSetVersion{}}
	svc.SetExperimentGetter(exps)
	svc.SetFeatureSetVersionGetter(fsvs)
	ws := uuid.New()
	exp := succeededExperiment(ws)
	exps.add(exp)
	fsv := &feature_engineering.FeatureSetVersion{ID: exp.FeatureSetVersionID, VersionNumber: 1, StorageKey: "fs/v1/f.csv"}
	fsvs.items[fsv.ID] = fsv

	m, err := svc.RegisterCandidate(ctx, RegisterCandidateInput{WorkspaceID: ws, Name: "m", ExperimentID: exp.ID})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	l, err := svc.Lineage(ctx, m.ID)
	if err != nil {
		t.Fatalf("Lineage: %v", err)
	}
	if l.Model.ID != m.ID {
		t.Errorf("lineage model mismatch")
	}
	if l.Experiment == nil || l.Experiment.ID != exp.ID {
		t.Errorf("lineage experiment mismatch: %+v", l.Experiment)
	}
	if l.FeatureSetVersion == nil || l.FeatureSetVersion.ID != fsv.ID {
		t.Errorf("lineage feature set version mismatch: %+v", l.FeatureSetVersion)
	}
}

func TestLineageNotFound(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	_, err := svc.Lineage(ctx, uuid.New())
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("expected not-found, got %v", err)
	}
}

// --- P-052 fakes ---

func (f *fakeRepo) UpdateStage(_ context.Context, id uuid.UUID, from, to Stage) (*Model, error) {
	m, ok := f.items[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "model not found")
	}
	if m.Stage != from {
		return nil, domerr.New(domerr.CodeConflict, "model is not in the "+string(from)+" stage")
	}
	m.Stage = to
	cp := *m
	return &cp, nil
}

func (f *fakeRepo) CreatePromotion(_ context.Context, in PromotionInput) (*Promotion, error) {
	p := &Promotion{
		ID: uuid.New(), ModelID: in.ModelID, WorkspaceID: in.WorkspaceID,
		Action: in.Action, FromStage: in.FromStage, ToStage: in.ToStage,
		CapabilityID: in.CapabilityID, Detail: in.Detail, CreatedBy: in.CreatedBy,
		CreatedAt: time.Now(),
	}
	if p.Detail == nil {
		p.Detail = map[string]any{}
	}
	f.promotions = append(f.promotions, p)
	return p, nil
}

func (f *fakeRepo) ListPromotionsByModel(_ context.Context, modelID uuid.UUID) ([]*Promotion, error) {
	var out []*Promotion
	for i := len(f.promotions) - 1; i >= 0; i-- {
		if f.promotions[i].ModelID == modelID {
			out = append(out, f.promotions[i])
		}
	}
	return out, nil
}

func (f *fakeRepo) ListActivationsByCapability(_ context.Context, capID uuid.UUID) ([]*Promotion, error) {
	var out []*Promotion
	for i := len(f.promotions) - 1; i >= 0; i-- {
		p := f.promotions[i]
		if p.CapabilityID != nil && *p.CapabilityID == capID &&
			(p.Action == ActionActivate || p.Action == ActionRollback) {
			out = append(out, p)
		}
	}
	return out, nil
}
