package training

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
	"github.com/aiforge/aiforge/internal/pkg/queue"
)

type fakeRepo struct {
	mu       sync.Mutex
	jobs     map[uuid.UUID]*Job
	createOK bool
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{jobs: map[uuid.UUID]*Job{}, createOK: true}
}

func (f *fakeRepo) Create(ctx context.Context, in SubmitInput) (*Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	j := &Job{
		ID: uuid.New(), WorkspaceID: in.WorkspaceID, FeatureSetVersionID: in.FeatureSetVersionID,
		Algorithm: in.Algorithm, Hyperparams: in.Hyperparams, Status: StatusQueued,
		MaxAttempts: in.MaxAttempts, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if j.MaxAttempts < 1 {
		j.MaxAttempts = 1
	}
	if j.Hyperparams == nil {
		j.Hyperparams = map[string]any{}
	}
	j.Result = map[string]any{}
	f.jobs[j.ID] = j
	return j, nil
}

func (f *fakeRepo) GetByID(ctx context.Context, id uuid.UUID) (*Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	j, ok := f.jobs[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "training job not found")
	}
	cp := *j
	return &cp, nil
}

func (f *fakeRepo) List(ctx context.Context, p ListParams) ([]*Job, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var all []*Job
	for _, j := range f.jobs {
		if j.WorkspaceID != p.WorkspaceID {
			continue
		}
		if p.Status != "" && j.Status != p.Status {
			continue
		}
		cp := *j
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

func (f *fakeRepo) UpdateStatus(ctx context.Context, id uuid.UUID, status Status) (*Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	j, ok := f.jobs[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "training job not found")
	}
	j.Status = status
	now := time.Now()
	switch status {
	case StatusRunning:
		j.StartedAt = &now
		j.Attempt++
	case StatusSucceeded, StatusFailed, StatusCancelled:
		j.FinishedAt = &now
	}
	cp := *j
	return &cp, nil
}

func (f *fakeRepo) UpdateResult(ctx context.Context, id uuid.UUID, result map[string]any, jobErr string) (*Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	j, ok := f.jobs[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "training job not found")
	}
	j.Result = result
	j.Error = jobErr
	cp := *j
	return &cp, nil
}

func (f *fakeRepo) CountByStatus(ctx context.Context, status Status) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := 0
	for _, j := range f.jobs {
		if j.Status == status {
			c++
		}
	}
	return c, nil
}

// recordingExecutor captures calls and returns a configurable result/error.
type recordingExecutor struct {
	mu     sync.Mutex
	calls  []uuid.UUID
	result *Result
	err    error
	delay  time.Duration
}

func (e *recordingExecutor) Execute(ctx context.Context, job *Job) (*Result, error) {
	e.mu.Lock()
	e.calls = append(e.calls, job.ID)
	e.mu.Unlock()
	if e.delay > 0 {
		select {
		case <-time.After(e.delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if e.err != nil {
		return nil, e.err
	}
	if e.result != nil {
		return e.result, nil
	}
	return &Result{Metrics: map[string]any{"acc": 0.9}}, nil
}

func newSvc(t *testing.T, exec Executor) (*Service, *fakeRepo, *queue.InProcess) {
	t.Helper()
	r := newFakeRepo()
	q := queue.NewInProcess()
	svc := NewService(r, q, exec, "jobs")
	stop, err := svc.StartWorker()
	if err != nil {
		t.Fatalf("StartWorker: %v", err)
	}
	t.Cleanup(func() { _ = stop(); _ = q.Close() })
	return svc, r, q
}

func waitForStatus(t *testing.T, svc *Service, id uuid.UUID, want Status, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		j, err := svc.Get(context.Background(), id)
		if err == nil && j.Status == want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	j, _ := svc.Get(context.Background(), id)
	t.Fatalf("job %s never reached status %q (last=%v)", id, want, j)
}

func TestSubmitAndWorkerSucceeds(t *testing.T) {
	svc, _, _ := newSvc(t, &recordingExecutor{})
	j, err := svc.Submit(context.Background(), SubmitInput{
		WorkspaceID: uuid.New(), FeatureSetVersionID: uuid.New(), Algorithm: "logistic_regression",
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if j.Status != StatusQueued {
		t.Errorf("status = %q, want queued", j.Status)
	}
	waitForStatus(t, svc, j.ID, StatusSucceeded, 2*time.Second)
	got, _ := svc.Get(context.Background(), j.ID)
	if got.Status != StatusSucceeded {
		t.Fatalf("status = %q, want succeeded", got.Status)
	}
	if got.Result["metrics"] == nil {
		t.Error("result metrics not populated")
	}
	if got.StartedAt == nil || got.FinishedAt == nil {
		t.Error("started/finished timestamps not set")
	}
}

func TestSubmitValidation(t *testing.T) {
	svc, _, _ := newSvc(t, &recordingExecutor{})
	if _, err := svc.Submit(context.Background(), SubmitInput{Algorithm: "x"}); err == nil {
		t.Fatal("expected error for missing workspace")
	}
	if _, err := svc.Submit(context.Background(), SubmitInput{WorkspaceID: uuid.New(), Algorithm: "x"}); err == nil {
		t.Fatal("expected error for missing feature_set_version")
	}
	if _, err := svc.Submit(context.Background(), SubmitInput{WorkspaceID: uuid.New(), FeatureSetVersionID: uuid.New()}); err == nil {
		t.Fatal("expected error for missing algorithm")
	}
}

func TestWorkerFailureMarksFailed(t *testing.T) {
	exec := &recordingExecutor{err: errors.New("boom")}
	svc, _, _ := newSvc(t, exec)
	j, _ := svc.Submit(context.Background(), SubmitInput{
		WorkspaceID: uuid.New(), FeatureSetVersionID: uuid.New(), Algorithm: "rf",
	})
	waitForStatus(t, svc, j.ID, StatusFailed, 2*time.Second)
	got, _ := svc.Get(context.Background(), j.ID)
	if got.Error != "boom" {
		t.Errorf("error = %q, want boom", got.Error)
	}
}

func TestCancelQueuedJob(t *testing.T) {
	// delay executor so the job stays queued long enough to cancel before run.
	exec := &recordingExecutor{delay: 50 * time.Millisecond}
	svc, _, _ := newSvc(t, exec)
	j, _ := svc.Submit(context.Background(), SubmitInput{
		WorkspaceID: uuid.New(), FeatureSetVersionID: uuid.New(), Algorithm: "rf",
	})
	c, err := svc.Cancel(context.Background(), j.ID)
	if err != nil || c.Status != StatusCancelled {
		t.Fatalf("cancel: %v status=%q", err, c.Status)
	}
}

func TestCancelSucceededRejected(t *testing.T) {
	svc, _, _ := newSvc(t, &recordingExecutor{})
	j, _ := svc.Submit(context.Background(), SubmitInput{
		WorkspaceID: uuid.New(), FeatureSetVersionID: uuid.New(), Algorithm: "rf",
	})
	waitForStatus(t, svc, j.ID, StatusSucceeded, 2*time.Second)
	_, err := svc.Cancel(context.Background(), j.ID)
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeInvalidInput {
		t.Fatalf("expected invalid_input, got %v", err)
	}
}

func TestRetryFailedJob(t *testing.T) {
	exec := &recordingExecutor{err: errors.New("transient")}
	svc, _, _ := newSvc(t, exec)
	j, _ := svc.Submit(context.Background(), SubmitInput{
		WorkspaceID: uuid.New(), FeatureSetVersionID: uuid.New(), Algorithm: "rf", MaxAttempts: 2,
	})
	waitForStatus(t, svc, j.ID, StatusFailed, 2*time.Second)
	// switch executor to success for the retry
	exec.err = nil
	j2, err := svc.Retry(context.Background(), j.ID)
	if err != nil {
		t.Fatalf("Retry: %v", err)
	}
	if j2.Status != StatusQueued {
		t.Fatalf("status = %q, want queued after retry", j2.Status)
	}
	waitForStatus(t, svc, j.ID, StatusSucceeded, 2*time.Second)
}

func TestRetryRejectedForNonFailed(t *testing.T) {
	svc, _, _ := newSvc(t, &recordingExecutor{})
	j, _ := svc.Submit(context.Background(), SubmitInput{
		WorkspaceID: uuid.New(), FeatureSetVersionID: uuid.New(), Algorithm: "rf",
	})
	if _, err := svc.Retry(context.Background(), j.ID); err == nil {
		t.Fatal("expected error retrying a non-failed job")
	}
}

func TestRetryMaxAttempts(t *testing.T) {
	exec := &recordingExecutor{err: errors.New("transient")}
	svc, _, _ := newSvc(t, exec)
	j, _ := svc.Submit(context.Background(), SubmitInput{
		WorkspaceID: uuid.New(), FeatureSetVersionID: uuid.New(), Algorithm: "rf", MaxAttempts: 1,
	})
	waitForStatus(t, svc, j.ID, StatusFailed, 2*time.Second)
	_, err := svc.Retry(context.Background(), j.ID)
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeInvalidInput {
		t.Fatalf("expected invalid_input for max attempts, got %v", err)
	}
}

func TestStatusTransitions(t *testing.T) {
	cases := []struct {
		from, to Status
		want     bool
	}{
		{StatusQueued, StatusRunning, true},
		{StatusQueued, StatusCancelled, true},
		{StatusRunning, StatusSucceeded, true},
		{StatusRunning, StatusFailed, true},
		{StatusFailed, StatusQueued, true},
		{StatusSucceeded, StatusRunning, false},
		{StatusSucceeded, StatusFailed, false},
		{StatusCancelled, StatusRunning, false},
	}
	for _, c := range cases {
		if got := c.from.CanTransitionTo(c.to); got != c.want {
			t.Errorf("%s -> %s = %v, want %v", c.from, c.to, got, c.want)
		}
	}
}

func TestGetNotFound(t *testing.T) {
	svc, _, _ := newSvc(t, &recordingExecutor{})
	_, err := svc.Get(context.Background(), uuid.New())
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("expected not-found, got %v", err)
	}
}

func TestListRequiresWorkspace(t *testing.T) {
	svc, _, _ := newSvc(t, &recordingExecutor{})
	if _, _, err := svc.List(context.Background(), ListParams{Page: 1, PageSize: 10}); err == nil {
		t.Fatal("expected error when workspace missing")
	}
}

// noopExecutor default produces a result with placeholder metrics; verify the
// service works without an explicit executor.
func TestDefaultExecutor(t *testing.T) {
	r := newFakeRepo()
	q := queue.NewInProcess()
	svc := NewService(r, q, nil, "jobs")
	stop, _ := svc.StartWorker()
	t.Cleanup(func() { _ = stop(); _ = q.Close() })
	j, _ := svc.Submit(context.Background(), SubmitInput{WorkspaceID: uuid.New(), FeatureSetVersionID: uuid.New(), Algorithm: "x"})
	waitForStatus(t, svc, j.ID, StatusSucceeded, 2*time.Second)
}
