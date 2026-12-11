package experiment

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

type fakeRepo struct {
	items map[uuid.UUID]*Experiment
	byJob map[uuid.UUID]uuid.UUID
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{items: map[uuid.UUID]*Experiment{}, byJob: map[uuid.UUID]uuid.UUID{}}
}

func (f *fakeRepo) Create(ctx context.Context, in CreateInput) (*Experiment, error) {
	if _, dup := f.byJob[in.JobID]; dup {
		return nil, domerr.New(domerr.CodeConflict, "experiment already exists for this job")
	}
	e := &Experiment{
		ID: uuid.New(), WorkspaceID: in.WorkspaceID, JobID: in.JobID,
		FeatureSetVersionID: in.FeatureSetVersionID, Algorithm: in.Algorithm,
		Params: in.Params, Status: StatusRunning, CreatedAt: time.Now(), UpdatedAt: time.Now(),
		CreatedBy: in.CreatedBy,
	}
	if e.Params == nil {
		e.Params = map[string]any{}
	}
	if e.Metrics == nil {
		e.Metrics = map[string]any{}
	}
	f.items[e.ID] = e
	f.byJob[in.JobID] = e.ID
	return e, nil
}

func (f *fakeRepo) GetByID(ctx context.Context, id uuid.UUID) (*Experiment, error) {
	e, ok := f.items[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "experiment not found")
	}
	cp := *e
	return &cp, nil
}

func (f *fakeRepo) GetByJobID(ctx context.Context, jobID uuid.UUID) (*Experiment, error) {
	id, ok := f.byJob[jobID]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "experiment not found")
	}
	cp := *f.items[id]
	return &cp, nil
}

func (f *fakeRepo) List(ctx context.Context, p ListParams) ([]*Experiment, int, error) {
	var all []*Experiment
	for _, e := range f.items {
		if p.WorkspaceID != (uuid.UUID{}) && e.WorkspaceID != p.WorkspaceID {
			continue
		}
		if p.Status != "" && e.Status != p.Status {
			continue
		}
		if p.Algorithm != "" && e.Algorithm != p.Algorithm {
			continue
		}
		if p.From != nil && e.CreatedAt.Before(*p.From) {
			continue
		}
		if p.To != nil && e.CreatedAt.After(*p.To) {
			continue
		}
		cp := *e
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

func (f *fakeRepo) Finalize(ctx context.Context, id uuid.UUID, in FinalizeInput) (*Experiment, error) {
	e, ok := f.items[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "experiment not found")
	}
	e.Status = in.Status
	e.Metrics = in.Metrics
	e.LogsRef = in.LogsRef
	e.ArtifactRef = in.ArtifactRef
	e.Error = in.Error
	now := time.Now()
	e.EndedAt = &now
	cp := *e
	return &cp, nil
}

func TestCreateAndFinalize(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	ws, job, fsv := uuid.New(), uuid.New(), uuid.New()
	e, err := svc.Create(ctx, CreateInput{WorkspaceID: ws, JobID: job, FeatureSetVersionID: fsv, Algorithm: "rf", Params: map[string]any{"n": 100}})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if e.Status != StatusRunning {
		t.Errorf("status = %q, want running", e.Status)
	}
	finalized, err := svc.FinalizeByJob(ctx, job, FinalizeInput{Status: StatusSucceeded, Metrics: map[string]any{"accuracy": 0.9}, ArtifactRef: "models/x/y.bin"})
	if err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	if finalized.Status != StatusSucceeded || finalized.ArtifactRef != "models/x/y.bin" {
		t.Errorf("finalize = %+v", finalized)
	}
	if finalized.Metrics["accuracy"] != 0.9 {
		t.Errorf("metrics not stored")
	}
}

func TestCreateValidation(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	if _, err := svc.Create(ctx, CreateInput{JobID: uuid.New(), FeatureSetVersionID: uuid.New(), Algorithm: "rf"}); err == nil {
		t.Fatal("expected error for missing workspace")
	}
	if _, err := svc.Create(ctx, CreateInput{WorkspaceID: uuid.New(), FeatureSetVersionID: uuid.New(), Algorithm: "rf"}); err == nil {
		t.Fatal("expected error for missing job")
	}
	if _, err := svc.Create(ctx, CreateInput{WorkspaceID: uuid.New(), JobID: uuid.New(), Algorithm: "rf"}); err == nil {
		t.Fatal("expected error for missing feature_set_version")
	}
	if _, err := svc.Create(ctx, CreateInput{WorkspaceID: uuid.New(), JobID: uuid.New(), FeatureSetVersionID: uuid.New()}); err == nil {
		t.Fatal("expected error for missing algorithm")
	}
}

func TestListFilters(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	ws := uuid.New()
	for _, algo := range []string{"rf", "rf", "gbm"} {
		_, _ = svc.Create(ctx, CreateInput{WorkspaceID: ws, JobID: uuid.New(), FeatureSetVersionID: uuid.New(), Algorithm: algo})
	}
	// other workspace
	_, _ = svc.Create(ctx, CreateInput{WorkspaceID: uuid.New(), JobID: uuid.New(), FeatureSetVersionID: uuid.New(), Algorithm: "rf"})

	exps, total, err := svc.List(ctx, ListParams{WorkspaceID: ws, Page: 1, PageSize: 100})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if total != 3 || len(exps) != 3 {
		t.Fatalf("total=%d len=%d, want 3/3", total, len(exps))
	}
	exps, total, _ = svc.List(ctx, ListParams{WorkspaceID: ws, Algorithm: "gbm"})
	if total != 1 || len(exps) != 1 {
		t.Errorf("algorithm filter: total=%d, want 1", total)
	}
}

func TestListRequiresWorkspace(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	if _, _, err := svc.List(ctx, ListParams{Page: 1, PageSize: 10}); err == nil {
		t.Fatal("expected error when workspace missing")
	}
}

func TestCompare(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	ws := uuid.New()
	a, _ := svc.Create(ctx, CreateInput{WorkspaceID: ws, JobID: uuid.New(), FeatureSetVersionID: uuid.New(), Algorithm: "rf", Params: map[string]any{"n": 100}})
	_, _ = svc.FinalizeByJob(ctx, a.JobID, FinalizeInput{Status: StatusSucceeded, Metrics: map[string]any{"accuracy": 0.9}})
	b, _ := svc.Create(ctx, CreateInput{WorkspaceID: ws, JobID: uuid.New(), FeatureSetVersionID: uuid.New(), Algorithm: "rf", Params: map[string]any{"n": 200}})
	_, _ = svc.FinalizeByJob(ctx, b.JobID, FinalizeInput{Status: StatusSucceeded, Metrics: map[string]any{"accuracy": 0.8}})

	res, err := svc.Compare(ctx, a.ID, b.ID)
	if err != nil {
		t.Fatalf("Compare: %v", err)
	}
	// params differ on n
	found := false
	for _, d := range res.ParamDiff {
		if d.Field == "n" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected param diff on n, got %+v", res.ParamDiff)
	}
	// metrics differ on accuracy
	found = false
	for _, d := range res.MetricDiff {
		if d.Field == "accuracy" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected metric diff on accuracy, got %+v", res.MetricDiff)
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

func TestRecorderHooks(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	ws, job, fsv := uuid.New(), uuid.New(), uuid.New()
	if err := svc.OnJobStart(ctx, ws, job, fsv, "rf", map[string]any{"n": 50}, nil); err != nil {
		t.Fatalf("OnJobStart: %v", err)
	}
	if err := svc.OnJobCompletion(ctx, job, "succeeded", map[string]any{"accuracy": 0.95}, "models/x/y.bin", "", ""); err != nil {
		t.Fatalf("OnJobCompletion: %v", err)
	}
	e, err := svc.GetByJobID(ctx, job)
	if err != nil || e.Status != StatusSucceeded || e.Metrics["accuracy"] != 0.95 {
		t.Fatalf("recorder hook outcome wrong: %+v err=%v", e, err)
	}
	if e.ArtifactRef != "models/x/y.bin" {
		t.Errorf("artifact ref = %q", e.ArtifactRef)
	}
}
