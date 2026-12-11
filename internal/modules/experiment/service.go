package experiment

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Service contains the business logic for experiments.
type Service struct {
	repo Repository
}

// NewService builds a Service backed by the given repository.
func NewService(r Repository) *Service {
	return &Service{repo: r}
}

// Create records a new experiment for a training job (status running).
func (s *Service) Create(ctx context.Context, in CreateInput) (*Experiment, error) {
	if in.WorkspaceID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "workspace_id is required")
	}
	if in.JobID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "job_id is required")
	}
	if in.FeatureSetVersionID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "feature_set_version_id is required")
	}
	if err := ValidateAlgorithm(in.Algorithm); err != nil {
		return nil, domerr.New(domerr.CodeInvalidInput, err.Error())
	}
	if in.Params == nil {
		in.Params = map[string]any{}
	}
	return s.repo.Create(ctx, in)
}

// Get returns the experiment with the given id.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Experiment, error) {
	return s.repo.GetByID(ctx, id)
}

// GetByJobID returns the experiment for a training job.
func (s *Service) GetByJobID(ctx context.Context, jobID uuid.UUID) (*Experiment, error) {
	return s.repo.GetByJobID(ctx, jobID)
}

// List returns a page of experiments matching the filters.
func (s *Service) List(ctx context.Context, p ListParams) ([]*Experiment, int, error) {
	if p.WorkspaceID == (uuid.UUID{}) {
		return nil, 0, domerr.New(domerr.CodeInvalidInput, "workspace_id is required")
	}
	if p.Status != "" && !p.Status.Valid() {
		return nil, 0, domerr.New(domerr.CodeInvalidInput, "invalid status filter")
	}
	if p.From != nil && p.To != nil && p.From.After(*p.To) {
		return nil, 0, domerr.New(domerr.CodeInvalidInput, "from must be <= to")
	}
	return s.repo.List(ctx, p)
}

// Compare returns the param and metric diff between two experiments.
func (s *Service) Compare(ctx context.Context, aID, bID uuid.UUID) (*CompareResult, error) {
	a, err := s.repo.GetByID(ctx, aID)
	if err != nil {
		return nil, err
	}
	b, err := s.repo.GetByID(ctx, bID)
	if err != nil {
		return nil, err
	}
	return &CompareResult{
		A:          a,
		B:          b,
		ParamDiff:  diffMaps(a.Params, b.Params),
		MetricDiff: diffMaps(a.Metrics, b.Metrics),
	}, nil
}

// FinalizeByJob finalizes the experiment for a job with the outcome.
func (s *Service) FinalizeByJob(ctx context.Context, jobID uuid.UUID, in FinalizeInput) (*Experiment, error) {
	if !in.Status.Valid() {
		return nil, domerr.New(domerr.CodeInvalidInput, "invalid status")
	}
	e, err := s.repo.GetByJobID(ctx, jobID)
	if err != nil {
		return nil, err
	}
	return s.repo.Finalize(ctx, e.ID, in)
}

// OnJobStart is the ExperimentRecorder hook called when a job starts running.
func (s *Service) OnJobStart(ctx context.Context, workspaceID, jobID, fsvID uuid.UUID, algorithm string, params map[string]any, createdBy *uuid.UUID) error {
	_, err := s.Create(ctx, CreateInput{
		WorkspaceID:         workspaceID,
		JobID:               jobID,
		FeatureSetVersionID: fsvID,
		Algorithm:           algorithm,
		Params:              params,
		CreatedBy:           createdBy,
	})
	return err
}

// OnJobCompletion is the ExperimentRecorder hook called when a job finishes.
// status is a training.Status string literal ("succeeded"/"failed"/"cancelled").
func (s *Service) OnJobCompletion(ctx context.Context, jobID uuid.UUID, status string, metrics map[string]any, artifactRef, logsRef, errMsg string) error {
	st := Status(status)
	if !st.Valid() {
		return domerr.New(domerr.CodeInvalidInput, "invalid status")
	}
	_, err := s.FinalizeByJob(ctx, jobID, FinalizeInput{
		Status:      st,
		Metrics:     metrics,
		ArtifactRef: artifactRef,
		LogsRef:     logsRef,
		Error:       errMsg,
	})
	return err
}

// diffMaps returns the keys where a and b differ (present in one but not the
// other, or different values). Values are compared by their JSON-marshalled
// representation so that nested maps/numbers compare consistently.
func diffMaps(a, b map[string]any) []FieldDiff {
	keys := map[string]bool{}
	for k := range a {
		keys[k] = true
	}
	for k := range b {
		keys[k] = true
	}
	var out []FieldDiff
	for k := range keys {
		va, oka := a[k]
		vb, okb := b[k]
		if !oka || !okb || !sameValue(va, vb) {
			out = append(out, FieldDiff{Field: k, A: va, B: vb})
		}
	}
	return out
}

func sameValue(a, b any) bool {
	return fmt.Sprintf("%v", a) == fmt.Sprintf("%v", b)
}

// now is overridable in tests.
var now = func() time.Time { return time.Now().UTC() }
