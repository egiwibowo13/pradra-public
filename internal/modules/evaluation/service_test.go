package evaluation

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/model_registry"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// fakeRepo is an in-memory Repository for service tests.
type fakeRepo struct {
	jobs map[uuid.UUID]*Job
}

func newFakeRepo() *fakeRepo { return &fakeRepo{jobs: map[uuid.UUID]*Job{}} }

func (f *fakeRepo) Create(_ context.Context, in SubmitInput, split Split) (*Job, error) {
	j := &Job{
		ID: uuid.New(), WorkspaceID: in.WorkspaceID, ModelID: in.ModelID,
		Status: StatusQueued, Split: split, Report: map[string]any{},
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	f.jobs[j.ID] = j
	return j, nil
}

func (f *fakeRepo) GetByID(_ context.Context, id uuid.UUID) (*Job, error) {
	j, ok := f.jobs[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "evaluation not found")
	}
	cp := *j
	return &cp, nil
}

func (f *fakeRepo) List(_ context.Context, p ListParams) ([]*Job, int, error) {
	var out []*Job
	for _, j := range f.jobs {
		if j.WorkspaceID != p.WorkspaceID {
			continue
		}
		if p.ModelID != (uuid.UUID{}) && j.ModelID != p.ModelID {
			continue
		}
		if p.Status != "" && j.Status != p.Status {
			continue
		}
		out = append(out, j)
	}
	return out, len(out), nil
}

func (f *fakeRepo) UpdateStatus(_ context.Context, id uuid.UUID, status Status, errMsg string) (*Job, error) {
	j, ok := f.jobs[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "evaluation not found")
	}
	j.Status = status
	j.Error = errMsg
	now := time.Now()
	if status == StatusRunning {
		j.StartedAt = &now
	}
	if status.IsTerminal() {
		j.FinishedAt = &now
	}
	return j, nil
}

func (f *fakeRepo) UpdateReport(_ context.Context, id uuid.UUID, report map[string]any) (*Job, error) {
	j, ok := f.jobs[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "evaluation not found")
	}
	j.Report = report
	return j, nil
}

func (f *fakeRepo) LatestSucceededByModel(_ context.Context, modelID uuid.UUID) (*Job, error) {
	var latest *Job
	for _, j := range f.jobs {
		if j.ModelID != modelID || j.Status != StatusSucceeded {
			continue
		}
		if latest == nil || j.CreatedAt.After(latest.CreatedAt) {
			latest = j
		}
	}
	if latest == nil {
		return nil, domerr.New(domerr.CodeNotFound, "no succeeded evaluation for this model")
	}
	return latest, nil
}

type fakeModelSource struct {
	models map[uuid.UUID]*model_registry.Model
}

func (f *fakeModelSource) Get(_ context.Context, id uuid.UUID) (*model_registry.Model, error) {
	m, ok := f.models[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "model not found")
	}
	return m, nil
}

type fakeVersionSource struct {
	ref FeatureSetVersionRef
	err error
}

func (f *fakeVersionSource) ResolveFeatureSetVersion(context.Context, uuid.UUID) (FeatureSetVersionRef, error) {
	return f.ref, f.err
}

type fakeEvaluator struct {
	report map[string]any
	err    error
	gotJob *Job
}

func (f *fakeEvaluator) Evaluate(_ context.Context, job *Job, _ *model_registry.Model, _ FeatureSetVersionRef) (map[string]any, error) {
	f.gotJob = job
	return f.report, f.err
}

func newTestService(t *testing.T) (*Service, *fakeRepo, uuid.UUID, uuid.UUID, *fakeEvaluator) {
	t.Helper()
	repo := newFakeRepo()
	wsID := uuid.New()
	modelID := uuid.New()
	models := &fakeModelSource{models: map[uuid.UUID]*model_registry.Model{
		modelID: {ID: modelID, WorkspaceID: wsID, FeatureSetVersionID: uuid.New(),
			ArtifactRef: "models/x/artifact.bin", Stage: model_registry.StageCandidate},
	}}
	ev := &fakeEvaluator{report: map[string]any{
		"problem_type": "classification",
		"metrics":      map[string]any{"accuracy": 0.9},
	}}
	svc := NewService(repo, false)
	svc.SetModelSource(models)
	svc.SetVersionSource(&fakeVersionSource{ref: FeatureSetVersionRef{
		StorageKey: "fs/v1/f.csv", TargetColumn: "label", ProblemType: "classification"}})
	svc.SetEvaluator(ev)
	return svc, repo, wsID, modelID, ev
}

func TestSubmitAndRunSucceeds(t *testing.T) {
	svc, repo, wsID, modelID, ev := newTestService(t)
	ctx := context.Background()

	job, err := svc.Submit(ctx, SubmitInput{WorkspaceID: wsID, ModelID: modelID})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if job.Status != StatusQueued {
		t.Fatalf("status = %s, want queued", job.Status)
	}
	if job.Split != DefaultSplit() {
		t.Fatalf("split = %+v, want default", job.Split)
	}

	if err := svc.Run(ctx, job.ID); err != nil {
		t.Fatalf("Run: %v", err)
	}
	got := repo.jobs[job.ID]
	if got.Status != StatusSucceeded {
		t.Fatalf("status = %s, want succeeded", got.Status)
	}
	if got.Report["problem_type"] != "classification" {
		t.Fatalf("report not persisted: %+v", got.Report)
	}
	if ev.gotJob == nil || ev.gotJob.ID != job.ID {
		t.Fatalf("evaluator not called with job")
	}
	if got.StartedAt == nil || got.FinishedAt == nil {
		t.Fatalf("timestamps not set")
	}
}

func TestRunFailureMarksFailedWithError(t *testing.T) {
	svc, repo, wsID, modelID, ev := newTestService(t)
	ev.err = errors.New("split ratios must sum to 1.0")
	ctx := context.Background()

	job, err := svc.Submit(ctx, SubmitInput{WorkspaceID: wsID, ModelID: modelID})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if err := svc.Run(ctx, job.ID); err == nil {
		t.Fatalf("Run should propagate the failure")
	}
	got := repo.jobs[job.ID]
	if got.Status != StatusFailed {
		t.Fatalf("status = %s, want failed", got.Status)
	}
	if got.Error == "" {
		t.Fatalf("error message not persisted")
	}
}

func TestSubmitValidation(t *testing.T) {
	svc, _, wsID, modelID, _ := newTestService(t)
	ctx := context.Background()

	cases := []struct {
		name string
		in   SubmitInput
	}{
		{"missing workspace", SubmitInput{ModelID: modelID}},
		{"missing model", SubmitInput{WorkspaceID: wsID}},
		{"unknown model", SubmitInput{WorkspaceID: wsID, ModelID: uuid.New()}},
		{"model in other workspace", SubmitInput{WorkspaceID: uuid.New(), ModelID: modelID}},
		{"bad split", SubmitInput{WorkspaceID: wsID, ModelID: modelID,
			Split: &Split{TrainRatio: 0.9, ValidationRatio: 0.2, TestRatio: 0.2, Seed: 1}}},
	}
	for _, tc := range cases {
		if _, err := svc.Submit(ctx, tc.in); err == nil {
			t.Errorf("%s: expected error", tc.name)
		}
	}
}

func TestReportOnlyForSucceeded(t *testing.T) {
	svc, _, wsID, modelID, _ := newTestService(t)
	ctx := context.Background()

	job, err := svc.Submit(ctx, SubmitInput{WorkspaceID: wsID, ModelID: modelID})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if _, err := svc.Report(ctx, job.ID); err == nil {
		t.Fatalf("report before success should fail")
	}
	if err := svc.Run(ctx, job.ID); err != nil {
		t.Fatalf("Run: %v", err)
	}
	report, err := svc.Report(ctx, job.ID)
	if err != nil {
		t.Fatalf("Report: %v", err)
	}
	if report["problem_type"] != "classification" {
		t.Fatalf("unexpected report: %+v", report)
	}
}

func TestLatestSucceededReport(t *testing.T) {
	svc, _, wsID, modelID, _ := newTestService(t)
	ctx := context.Background()

	if _, err := svc.LatestSucceededReport(ctx, modelID); err == nil {
		t.Fatalf("expected not-found before any evaluation")
	}
	job, _ := svc.Submit(ctx, SubmitInput{WorkspaceID: wsID, ModelID: modelID})
	if err := svc.Run(ctx, job.ID); err != nil {
		t.Fatalf("Run: %v", err)
	}
	report, err := svc.LatestSucceededReport(ctx, modelID)
	if err != nil {
		t.Fatalf("LatestSucceededReport: %v", err)
	}
	if report["problem_type"] != "classification" {
		t.Fatalf("unexpected report: %+v", report)
	}
}

func TestRunTwiceRejected(t *testing.T) {
	svc, _, wsID, modelID, _ := newTestService(t)
	ctx := context.Background()
	job, _ := svc.Submit(ctx, SubmitInput{WorkspaceID: wsID, ModelID: modelID})
	if err := svc.Run(ctx, job.ID); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if err := svc.Run(ctx, job.ID); err == nil {
		t.Fatalf("second Run should be rejected")
	}
}

func TestGetNotFound(t *testing.T) {
	svc, _, _, _, _ := newTestService(t)
	if _, err := svc.Get(context.Background(), uuid.New()); err == nil {
		t.Fatalf("expected not-found")
	}
}

func TestListRequiresWorkspace(t *testing.T) {
	svc, _, _, _, _ := newTestService(t)
	if _, _, err := svc.List(context.Background(), ListParams{}); err == nil {
		t.Fatalf("expected validation error")
	}
}
