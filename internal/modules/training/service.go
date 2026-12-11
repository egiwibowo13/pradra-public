package training

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
	"github.com/aiforge/aiforge/internal/pkg/queue"
)

// Executor runs a single training job against the (future) Python training
// runtime. P-040 ships a StubExecutor; P-041 replaces it with a client that
// dispatches to the Python worker and reports results back.
type Executor interface {
	// Execute runs the job. The returned Result is persisted on success; a
	// non-nil error marks the job failed. The context is cancelled when the
	// job is cancelled via the API, signalling the executor to stop.
	Execute(ctx context.Context, job *Job) (*Result, error)
}

// ExperimentRecorder records experiment lifecycle events for jobs. The
// concrete implementation is the experiment service (P-043); using an
// interface keeps the training module decoupled from experiment types.
type ExperimentRecorder interface {
	OnJobStart(ctx context.Context, workspaceID, jobID, featureSetVersionID uuid.UUID, algorithm string, params map[string]any, createdBy *uuid.UUID) error
	OnJobCompletion(ctx context.Context, jobID uuid.UUID, status string, metrics map[string]any, artifactRef, logsRef, errMsg string) error
}

// Result is the outcome of a training run, persisted in the job's result
// column. The ArtifactKey references the object-storage key of the trained
// model binary (filled by P-041's Python runtime).
type Result struct {
	Metrics     map[string]any `json:"metrics,omitempty"`
	ArtifactKey string         `json:"artifact_key,omitempty"`
}

// Service contains the business logic for training jobs.
type Service struct {
	repo     Repository
	queue    queue.Queue
	executor Executor
	recorder ExperimentRecorder
	subject  string
}

// NewService builds a Service. queue may be nil (jobs are recorded but not
// dispatched); executor may be nil (worker uses a no-op). subject is the queue
// subject used for training jobs.
func NewService(r Repository, q queue.Queue, exec Executor, subject string) *Service {
	if subject == "" {
		subject = "jobs"
	}
	if exec == nil {
		exec = noopExecutor{}
	}
	return &Service{repo: r, queue: q, executor: exec, subject: subject}
}

// SetRecorder wires the experiment recorder (P-043). When nil, no experiment
// records are created.
func (s *Service) SetRecorder(r ExperimentRecorder) { s.recorder = r }

// Submit validates input, creates a queued job, and publishes it to the queue
// for the worker to dispatch.
func (s *Service) Submit(ctx context.Context, in SubmitInput) (*Job, error) {
	if in.WorkspaceID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "workspace_id is required")
	}
	if in.FeatureSetVersionID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "feature_set_version_id is required")
	}
	in.Algorithm = strings.TrimSpace(in.Algorithm)
	if err := ValidateAlgorithm(in.Algorithm); err != nil {
		return nil, domerr.New(domerr.CodeInvalidInput, err.Error())
	}
	if in.Hyperparams == nil {
		in.Hyperparams = map[string]any{}
	}
	if err := ValidateHyperparams(in.Hyperparams); err != nil {
		return nil, domerr.New(domerr.CodeInvalidInput, err.Error())
	}
	j, err := s.repo.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	if err := s.publish(ctx, j.ID); err != nil {
		// The job is still queued; a background reaper re-dispatches pending
		// queued jobs on startup. Surface the publish failure as a non-fatal
		// error in logs rather than rolling the job back.
		return j, fmt.Errorf("training: publish job (will retry on startup): %w", err)
	}
	return j, nil
}

func (s *Service) publish(ctx context.Context, id uuid.UUID) error {
	if s.queue == nil {
		return nil
	}
	payload, _ := json.Marshal(map[string]string{"job_id": id.String()})
	return s.queue.Publish(ctx, s.subject, queue.Message{ID: id.String(), Body: payload})
}

// Get returns the job with the given id.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Job, error) {
	return s.repo.GetByID(ctx, id)
}

// List returns a page of jobs within a workspace.
func (s *Service) List(ctx context.Context, p ListParams) ([]*Job, int, error) {
	if p.WorkspaceID == (uuid.UUID{}) {
		return nil, 0, domerr.New(domerr.CodeInvalidInput, "workspace_id is required")
	}
	if p.Status != "" && !p.Status.Valid() {
		return nil, 0, domerr.New(domerr.CodeInvalidInput, "invalid status filter")
	}
	return s.repo.List(ctx, p)
}

// Cancel stops a queued or running job. For a running job the executor's
// context is cancelled (best-effort); the worker observes the status change.
func (s *Service) Cancel(ctx context.Context, id uuid.UUID) (*Job, error) {
	j, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if !j.Status.CanTransitionTo(StatusCancelled) {
		return nil, domerr.New(domerr.CodeInvalidInput,
			fmt.Sprintf("cannot cancel a %s job", j.Status))
	}
	return s.repo.UpdateStatus(ctx, id, StatusCancelled)
}

// Retry re-queues a failed job for another attempt (bounded by MaxAttempts).
func (s *Service) Retry(ctx context.Context, id uuid.UUID) (*Job, error) {
	j, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if j.Status != StatusFailed {
		return nil, domerr.New(domerr.CodeInvalidInput, "only failed jobs can be retried")
	}
	if j.Attempt >= j.MaxAttempts {
		return nil, domerr.New(domerr.CodeInvalidInput,
			fmt.Sprintf("max attempts (%d) reached", j.MaxAttempts))
	}
	j2, err := s.repo.UpdateStatus(ctx, id, StatusQueued)
	if err != nil {
		return nil, err
	}
	if err := s.publish(ctx, id); err != nil {
		return j2, fmt.Errorf("training: publish retry: %w", err)
	}
	return j2, nil
}

// startWorker subscribes the service's worker to the queue. It returns an
// unsubscribe function and blocks until the subscription is established.
func (s *Service) startWorker() (func() error, error) {
	if s.queue == nil {
		return func() error { return nil }, nil
	}
	return s.queue.Subscribe(s.subject, s.handle)
}

// handle is invoked by the queue for each published job.
func (s *Service) handle(ctx context.Context, m queue.Message) error {
	id, err := uuid.Parse(m.ID)
	if err != nil {
		return err
	}
	return s.process(ctx, id)
}

// process runs a single job through the executor and records the outcome.
func (s *Service) process(ctx context.Context, id uuid.UUID) error {
	j, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if j.Status == StatusCancelled {
		return nil
	}
	if j.Status != StatusQueued {
		// Already processed or in flight; ignore duplicate delivery.
		return nil
	}
	if _, err := s.repo.UpdateStatus(ctx, id, StatusRunning); err != nil {
		return err
	}
	j, _ = s.repo.GetByID(ctx, id) // refresh to get started_at

	// Record the experiment as running (P-043). Errors here are non-fatal — the
	// job still runs; the experiment simply won't be tracked.
	if s.recorder != nil {
		_ = s.recorder.OnJobStart(ctx, j.WorkspaceID, j.ID, j.FeatureSetVersionID,
			j.Algorithm, j.Hyperparams, j.CreatedBy)
	}

	res, execErr := s.executor.Execute(ctx, j)
	artifactKey := ""
	if res != nil {
		artifactKey = res.ArtifactKey
	}
	if execErr != nil {
		_, _ = s.repo.UpdateResult(ctx, id, nil, execErr.Error())
		_, _ = s.repo.UpdateStatus(ctx, id, StatusFailed)
		if s.recorder != nil {
			_ = s.recorder.OnJobCompletion(ctx, id, "failed", nil, artifactKey, "", execErr.Error())
		}
		return execErr
	}
	resultMap := map[string]any{}
	if res != nil {
		if res.Metrics != nil {
			resultMap["metrics"] = res.Metrics
		}
		if res.ArtifactKey != "" {
			resultMap["artifact_key"] = res.ArtifactKey
		}
	}
	if len(resultMap) == 0 {
		resultMap = nil
	}
	if _, err := s.repo.UpdateResult(ctx, id, resultMap, ""); err != nil {
		return err
	}
	if _, err := s.repo.UpdateStatus(ctx, id, StatusSucceeded); err != nil {
		return err
	}
	if s.recorder != nil {
		metrics := map[string]any{}
		if res != nil {
			metrics = res.Metrics
		}
		_ = s.recorder.OnJobCompletion(ctx, id, "succeeded", metrics, artifactKey, "", "")
	}
	return nil
}

// noopExecutor is the default executor when none is wired (P-040). It returns a
// trivial success so the orchestration end-to-end can be exercised without the
// Python runtime (P-041).
type noopExecutor struct{}

func (noopExecutor) Execute(ctx context.Context, job *Job) (*Result, error) {
	// Simulate a tiny training run so cancellation can be observed.
	select {
	case <-time.After(10 * time.Millisecond):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return &Result{Metrics: map[string]any{"placeholder": 1.0}}, nil
}
