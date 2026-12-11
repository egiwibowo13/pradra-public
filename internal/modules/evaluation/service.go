package evaluation

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/model_registry"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// runTimeout bounds one evaluation run against the Python runtime.
const runTimeout = 30 * time.Minute

// ModelSource resolves the model under evaluation. Implemented by
// *model_registry.Service; kept as an interface for tests.
type ModelSource interface {
	Get(ctx context.Context, id uuid.UUID) (*model_registry.Model, error)
}

// FeatureSetVersionRef is the resolved view of a feature set version the
// evaluator needs: where the materialized CSV lives and how to read it.
type FeatureSetVersionRef struct {
	StorageKey   string
	TargetColumn string
	ProblemType  string
}

// VersionSource resolves a feature set version id into the evaluator's ref.
type VersionSource interface {
	ResolveFeatureSetVersion(ctx context.Context, fsvID uuid.UUID) (FeatureSetVersionRef, error)
}

// Evaluator executes one evaluation run and returns the report JSON.
// Implemented by RemoteEvaluator (Python runtime over HTTP).
type Evaluator interface {
	Evaluate(ctx context.Context, job *Job, model *model_registry.Model, ref FeatureSetVersionRef) (map[string]any, error)
}

// Service contains the business logic for the evaluation pipeline.
type Service struct {
	repo      Repository
	models    ModelSource
	versions  VersionSource
	evaluator Evaluator
	async     bool
}

// NewService builds a Service backed by the given repository. When async is
// true, Submit dispatches the run in a background goroutine; tests pass
// false and drive Run directly.
func NewService(r Repository, async bool) *Service {
	return &Service{repo: r, async: async}
}

// SetModelSource wires the model lookup.
func (s *Service) SetModelSource(m ModelSource) { s.models = m }

// SetVersionSource wires the feature set version resolver.
func (s *Service) SetVersionSource(v VersionSource) { s.versions = v }

// SetEvaluator wires the evaluation executor.
func (s *Service) SetEvaluator(e Evaluator) { s.evaluator = e }

// Submit validates the request, creates a queued evaluation job, and (when
// async) starts the run in the background.
func (s *Service) Submit(ctx context.Context, in SubmitInput) (*Job, error) {
	if in.WorkspaceID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "workspace_id is required")
	}
	if in.ModelID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "model_id is required")
	}
	if s.models == nil {
		return nil, domerr.New(domerr.CodeInvalidInput, "model lookup not configured")
	}
	m, err := s.models.Get(ctx, in.ModelID)
	if err != nil {
		return nil, err
	}
	if m.WorkspaceID != in.WorkspaceID {
		return nil, domerr.New(domerr.CodeInvalidInput, "model does not belong to workspace")
	}
	split := DefaultSplit()
	if in.Split != nil {
		split = *in.Split
		if split.Seed == 0 {
			split.Seed = DefaultSplit().Seed
		}
	}
	if err := split.Validate(); err != nil {
		return nil, err
	}
	job, err := s.repo.Create(ctx, in, split)
	if err != nil {
		return nil, err
	}
	if s.async {
		go func(id uuid.UUID) {
			runCtx, cancel := context.WithTimeout(context.Background(), runTimeout)
			defer cancel()
			_ = s.Run(runCtx, id)
		}(job.ID)
	}
	return job, nil
}

// Run executes a queued evaluation: resolve model + feature set version,
// call the evaluator, persist the report, and finalize the status. The
// report (or the error) is persisted even on failure paths so runs stay
// auditable.
func (s *Service) Run(ctx context.Context, id uuid.UUID) error {
	job, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if job.Status.IsTerminal() {
		return domerr.New(domerr.CodeConflict, "evaluation already finished")
	}
	if _, err := s.repo.UpdateStatus(ctx, id, StatusRunning, ""); err != nil {
		return err
	}
	report, err := s.execute(ctx, job)
	if err != nil {
		_, uerr := s.repo.UpdateStatus(ctx, id, StatusFailed, err.Error())
		if uerr != nil {
			return uerr
		}
		return err
	}
	if _, err := s.repo.UpdateReport(ctx, id, report); err != nil {
		return err
	}
	_, err = s.repo.UpdateStatus(ctx, id, StatusSucceeded, "")
	return err
}

func (s *Service) execute(ctx context.Context, job *Job) (map[string]any, error) {
	if s.evaluator == nil {
		return nil, domerr.New(domerr.CodeInternal, "evaluation runtime is not configured")
	}
	if s.versions == nil {
		return nil, domerr.New(domerr.CodeInternal, "feature set version resolver is not configured")
	}
	m, err := s.models.Get(ctx, job.ModelID)
	if err != nil {
		return nil, err
	}
	ref, err := s.versions.ResolveFeatureSetVersion(ctx, m.FeatureSetVersionID)
	if err != nil {
		return nil, err
	}
	if ref.StorageKey == "" {
		return nil, domerr.New(domerr.CodeNotFound, "feature set version has no materialized storage key")
	}
	return s.evaluator.Evaluate(ctx, job, m, ref)
}

// Get returns the evaluation with the given id.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Job, error) {
	return s.repo.GetByID(ctx, id)
}

// List returns a page of evaluations matching the filters.
func (s *Service) List(ctx context.Context, p ListParams) ([]*Job, int, error) {
	if p.WorkspaceID == (uuid.UUID{}) {
		return nil, 0, domerr.New(domerr.CodeInvalidInput, "workspace_id is required")
	}
	return s.repo.List(ctx, p)
}

// Report returns the persisted report of a succeeded evaluation.
func (s *Service) Report(ctx context.Context, id uuid.UUID) (map[string]any, error) {
	job, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if job.Status != StatusSucceeded {
		return nil, domerr.New(domerr.CodeInvalidInput, "report is only available for succeeded evaluations")
	}
	return job.Report, nil
}

// LatestSucceededReport returns the report of the most recent succeeded
// evaluation for a model. Used by the acceptance gate (P-051/P-052).
func (s *Service) LatestSucceededReport(ctx context.Context, modelID uuid.UUID) (map[string]any, error) {
	job, err := s.repo.LatestSucceededByModel(ctx, modelID)
	if err != nil {
		return nil, err
	}
	return job.Report, nil
}
