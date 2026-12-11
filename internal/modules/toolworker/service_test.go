package toolworker

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/agenttool"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// fakeRepo is an in-memory Repository with the same lease semantics as the SQL
// one. Concurrency is guarded so the claim-race test is meaningful.
type fakeRepo struct {
	mu      sync.Mutex
	pools   map[uuid.UUID]*Pool
	workers map[uuid.UUID]*Worker
	jobs    map[uuid.UUID]*Job
	order   []uuid.UUID
	now     func() time.Time
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{
		pools:   map[uuid.UUID]*Pool{},
		workers: map[uuid.UUID]*Worker{},
		jobs:    map[uuid.UUID]*Job{},
		now:     time.Now,
	}
}

func (f *fakeRepo) CreatePool(_ context.Context, in PoolUpsertInput) (*Pool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := &Pool{ID: uuid.New(), OrgID: in.OrgID, Name: in.Name,
		Description: in.Description, Status: in.Status}
	f.pools[p.ID] = p
	return p, nil
}

func (f *fakeRepo) GetPool(_ context.Context, id uuid.UUID) (*Pool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if p, ok := f.pools[id]; ok {
		return p, nil
	}
	return nil, domerr.New(domerr.CodeNotFound, "tool worker pool not found")
}

func (f *fakeRepo) GetPoolByName(_ context.Context, orgID uuid.UUID, name string) (*Pool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range f.pools {
		if p.OrgID == orgID && strings.EqualFold(p.Name, name) {
			return p, nil
		}
	}
	return nil, domerr.New(domerr.CodeNotFound, "tool worker pool not found")
}

func (f *fakeRepo) ListPools(_ context.Context, orgID uuid.UUID) ([]*Pool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*Pool
	for _, p := range f.pools {
		if p.OrgID == orgID {
			out = append(out, p)
		}
	}
	return out, nil
}

func (f *fakeRepo) UpdatePool(_ context.Context, id uuid.UUID, in PoolUpsertInput) (*Pool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.pools[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "tool worker pool not found")
	}
	p.Name, p.Description, p.Status = in.Name, in.Description, in.Status
	return p, nil
}

func (f *fakeRepo) DeletePool(_ context.Context, id uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.pools, id)
	return nil
}

func (f *fakeRepo) UpsertWorker(_ context.Context, poolID uuid.UUID, instanceID, sdkVersion string, tools []string) (*Worker, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, w := range f.workers {
		if w.PoolID == poolID && w.InstanceID == instanceID {
			w.SDKVersion, w.ToolNames, w.LastSeenAt = sdkVersion, tools, f.now()
			return w, nil
		}
	}
	w := &Worker{ID: uuid.New(), PoolID: poolID, InstanceID: instanceID,
		SDKVersion: sdkVersion, ToolNames: tools, LastSeenAt: f.now()}
	f.workers[w.ID] = w
	return w, nil
}

func (f *fakeRepo) ListWorkers(_ context.Context, poolID uuid.UUID) ([]*Worker, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*Worker
	for _, w := range f.workers {
		if w.PoolID == poolID {
			out = append(out, w)
		}
	}
	return out, nil
}

func (f *fakeRepo) Enqueue(_ context.Context, j *Job) (*Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := *j
	out.ID = uuid.New()
	out.Status = JobPending
	if out.MaxAttempts < 1 {
		out.MaxAttempts = 1
	}
	f.jobs[out.ID] = &out
	f.order = append(f.order, out.ID)
	return &out, nil
}

func (f *fakeRepo) GetJob(_ context.Context, id uuid.UUID) (*Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	j, ok := f.jobs[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "tool job not found")
	}
	cp := *j
	return &cp, nil
}

// Claim mirrors the SQL SKIP LOCKED behaviour: under the same lock, exactly one
// caller can take a given pending row.
func (f *fakeRepo) Claim(_ context.Context, poolID uuid.UUID, claimedBy string, lease time.Duration) (*Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, id := range f.order {
		j := f.jobs[id]
		if j.PoolID != poolID || j.Status != JobPending {
			continue
		}
		exp := f.now().Add(lease)
		j.Status, j.Attempt, j.ClaimedBy, j.LeaseExpiresAt = JobRunning, j.Attempt+1, claimedBy, &exp
		cp := *j
		return &cp, nil
	}
	return nil, nil
}

func (f *fakeRepo) Complete(_ context.Context, id uuid.UUID, claimedBy string, result map[string]any, errMsg string) (*Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	j, ok := f.jobs[id]
	if !ok || j.Status != JobRunning || j.ClaimedBy != claimedBy {
		return nil, domerr.New(domerr.CodeConflict, "job is not running under this worker's lease")
	}
	j.Result, j.Error = result, errMsg
	j.Status = JobSucceeded
	if errMsg != "" {
		j.Status = JobFailed
	}
	j.LeaseExpiresAt = nil
	cp := *j
	return &cp, nil
}

func (f *fakeRepo) Heartbeat(_ context.Context, id uuid.UUID, claimedBy string, lease time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	j, ok := f.jobs[id]
	if !ok || j.Status != JobRunning || j.ClaimedBy != claimedBy {
		return domerr.New(domerr.CodeConflict, "job is not running under this worker's lease")
	}
	exp := f.now().Add(lease)
	j.LeaseExpiresAt = &exp
	return nil
}

func (f *fakeRepo) ReapExpired(_ context.Context) (int, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var requeued, failed int
	for _, j := range f.jobs {
		if j.Status != JobRunning || j.LeaseExpiresAt == nil || j.LeaseExpiresAt.After(f.now()) {
			continue
		}
		if j.Attempt < j.MaxAttempts {
			j.Status, j.ClaimedBy, j.LeaseExpiresAt = JobPending, "", nil
			requeued++
			continue
		}
		j.Status, j.LeaseExpiresAt = JobFailed, nil
		j.Error = "worker lease expired before a result was reported"
		failed++
	}
	return requeued, failed, nil
}

// fakeRegistry satisfies ToolRegistry.
type fakeRegistry struct {
	res     *agenttool.RegisterResult
	err     error
	count   int
	lastIn  agenttool.RegisterManifestInput
	callCnt int
}

func (f *fakeRegistry) RegisterManifest(_ context.Context, in agenttool.RegisterManifestInput) (*agenttool.RegisterResult, error) {
	f.callCnt++
	f.lastIn = in
	if f.err != nil {
		return nil, f.err
	}
	if f.res == nil {
		return &agenttool.RegisterResult{}, nil
	}
	return f.res, nil
}

func (f *fakeRegistry) CountByPool(context.Context, uuid.UUID) (int, error) { return f.count, nil }

func fixture(t *testing.T) (*Service, *fakeRepo, uuid.UUID, *Pool) {
	t.Helper()
	repo := newFakeRepo()
	svc := NewService(repo)
	svc.SetToolRegistry(&fakeRegistry{})
	// Short timings so the tests exercise the machinery, not the clock.
	svc.SetTimings(200*time.Millisecond, 300*time.Millisecond)
	orgID := uuid.New()
	pool, err := svc.CreatePool(context.Background(), PoolUpsertInput{OrgID: orgID, Name: "acme"})
	if err != nil {
		t.Fatalf("create pool: %v", err)
	}
	return svc, repo, orgID, pool
}

func TestInvokeRoundTrip(t *testing.T) {
	svc, _, orgID, pool := fixture(t)

	// A worker claims and answers while Invoke is blocked.
	go func() {
		for {
			job, err := svc.Claim(context.Background(), orgID, "acme", "w1")
			if err != nil || job == nil {
				continue
			}
			_ = svc.Complete(context.Background(), job.JobID, "w1",
				map[string]any{"status": "in_transit", "echo": job.Principal["tenant_id"]}, "")
			return
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := svc.Invoke(ctx, agenttool.ExternalCall{
		OrgID: orgID, Pool: pool.Name, ToolID: uuid.New(), ToolName: "get_order_status",
		Args:      map[string]any{"order_id": float64(1)},
		Principal: map[string]any{"tenant_id": "store-a"},
		Retryable: true,
	})
	if err != nil {
		t.Fatalf("invoke: %v", err)
	}
	if out["status"] != "in_transit" {
		t.Fatalf("result did not come back: %+v", out)
	}
	// The principal reached the handler — that is the whole point of D6.
	if out["echo"] != "store-a" {
		t.Fatalf("principal did not reach the worker: %+v", out)
	}
}

// No worker connected: the caller's deadline ends the wait and the error
// becomes an OutcomeFailed upstream — a run must never hang forever.
func TestInvokeTimesOutWithoutAWorker(t *testing.T) {
	svc, _, orgID, pool := fixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()

	_, err := svc.Invoke(ctx, agenttool.ExternalCall{
		OrgID: orgID, Pool: pool.Name, ToolID: uuid.New(), ToolName: "t",
	})
	if err == nil {
		t.Fatal("invoke returned success with no worker connected")
	}
	if !strings.Contains(err.Error(), "timed out waiting for a worker") {
		t.Fatalf("unexpected error: %v", err)
	}
}

// A handler that threw comes back as a failed job, not a transport error.
func TestInvokeSurfacesHandlerError(t *testing.T) {
	svc, _, orgID, pool := fixture(t)
	go func() {
		for {
			job, err := svc.Claim(context.Background(), orgID, "acme", "w1")
			if err != nil || job == nil {
				continue
			}
			_ = svc.Complete(context.Background(), job.JobID, "w1", nil, "order service unreachable")
			return
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, err := svc.Invoke(ctx, agenttool.ExternalCall{
		OrgID: orgID, Pool: pool.Name, ToolID: uuid.New(), ToolName: "t",
	})
	if err == nil || !strings.Contains(err.Error(), "order service unreachable") {
		t.Fatalf("handler error did not surface: %v", err)
	}
}

// Two replicas polling the same pool must not both get the same job.
func TestClaimHandsOneJobToOneWorker(t *testing.T) {
	svc, repo, orgID, pool := fixture(t)
	if _, err := repo.Enqueue(context.Background(), &Job{
		PoolID: pool.ID, ToolID: uuid.New(), ToolName: "t", MaxAttempts: 1,
	}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}

	var wg sync.WaitGroup
	results := make([]*ClaimedJob, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			j, _ := svc.Claim(context.Background(), orgID, "acme", "w"+string(rune('1'+i)))
			results[i] = j
		}(i)
	}
	wg.Wait()

	got := 0
	for _, r := range results {
		if r != nil {
			got++
		}
	}
	if got != 1 {
		t.Fatalf("want exactly 1 worker to claim the job, got %d", got)
	}
}

// A read_only job whose worker died goes back to the queue.
func TestReaperRequeuesReadOnly(t *testing.T) {
	svc, repo, orgID, pool := fixture(t)
	if _, err := repo.Enqueue(context.Background(), &Job{
		PoolID: pool.ID, ToolID: uuid.New(), ToolName: "t", MaxAttempts: 2,
	}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	claimed, err := svc.Claim(context.Background(), orgID, "acme", "w1")
	if err != nil || claimed == nil {
		t.Fatalf("claim: %v", err)
	}

	// The worker dies: advance the clock past the lease.
	repo.now = func() time.Time { return time.Now().Add(time.Hour) }
	svc.ReapOnce(context.Background())

	j, _ := repo.GetJob(context.Background(), claimed.JobID)
	if j.Status != JobPending {
		t.Fatalf("a read_only job should return to the queue, got %s", j.Status)
	}
}

// A write job whose worker died is FAILED, never re-sent: the side effect may
// already have happened.
func TestReaperFailsWriteJobInsteadOfRetrying(t *testing.T) {
	svc, repo, orgID, pool := fixture(t)
	if _, err := repo.Enqueue(context.Background(), &Job{
		PoolID: pool.ID, ToolID: uuid.New(), ToolName: "issue_refund", MaxAttempts: 1,
	}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	claimed, err := svc.Claim(context.Background(), orgID, "acme", "w1")
	if err != nil || claimed == nil {
		t.Fatalf("claim: %v", err)
	}

	repo.now = func() time.Time { return time.Now().Add(time.Hour) }
	svc.ReapOnce(context.Background())

	j, _ := repo.GetJob(context.Background(), claimed.JobID)
	if j.Status != JobFailed {
		t.Fatalf("a write job must fail rather than be re-sent, got %s", j.Status)
	}
}

// A worker whose lease already lapsed must not overwrite the newer attempt.
func TestCompleteRefusesAfterLeaseLost(t *testing.T) {
	svc, repo, orgID, pool := fixture(t)
	if _, err := repo.Enqueue(context.Background(), &Job{
		PoolID: pool.ID, ToolID: uuid.New(), ToolName: "t", MaxAttempts: 2,
	}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	first, _ := svc.Claim(context.Background(), orgID, "acme", "w1")
	repo.now = func() time.Time { return time.Now().Add(time.Hour) }
	svc.ReapOnce(context.Background())
	if _, err := svc.Claim(context.Background(), orgID, "acme", "w2"); err != nil {
		t.Fatalf("re-claim: %v", err)
	}

	err := svc.Complete(context.Background(), first.JobID, "w1", map[string]any{"stale": true}, "")
	if err == nil {
		t.Fatal("the evicted worker overwrote the newer attempt's result")
	}
}

// Retryability is decided by the CALLER's side-effect class, not by the worker.
func TestInvokeAttemptsFollowRetryability(t *testing.T) {
	svc, repo, orgID, pool := fixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_, _ = svc.Invoke(ctx, agenttool.ExternalCall{
		OrgID: orgID, Pool: pool.Name, ToolID: uuid.New(), ToolName: "issue_refund",
		Retryable: false,
	})

	repo.mu.Lock()
	defer repo.mu.Unlock()
	for _, j := range repo.jobs {
		if j.MaxAttempts != 1 {
			t.Fatalf("a non-retryable call must get exactly 1 attempt, got %d", j.MaxAttempts)
		}
	}
}

func TestInvokeRefusesDisabledPool(t *testing.T) {
	svc, _, orgID, pool := fixture(t)
	if _, err := svc.UpdatePool(context.Background(), pool.ID,
		PoolUpsertInput{Name: pool.Name, Status: PoolDisabled}); err != nil {
		t.Fatalf("disable: %v", err)
	}
	_, err := svc.Invoke(context.Background(), agenttool.ExternalCall{
		OrgID: orgID, Pool: pool.Name, ToolID: uuid.New(), ToolName: "t",
	})
	if err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("a disabled pool should refuse dispatch, got %v", err)
	}
}

// The principal is opaque, but its SHAPE is bounded: it rides every job row and
// every claim response.
func TestPrincipalShapeIsBounded(t *testing.T) {
	if err := ValidatePrincipal(map[string]any{"tenant_id": "a"}, maxPrincipalBytes+1); err == nil {
		t.Fatal("an oversized principal was accepted")
	}
	if err := ValidatePrincipal(map[string]any{"job_id": "spoof"}, 20); err == nil {
		t.Fatal("a reserved key was accepted")
	}
	if err := ValidatePrincipal(map[string]any{"tenant_id": "store-a"}, 20); err != nil {
		t.Fatalf("a normal principal was rejected: %v", err)
	}
}

// Registration reconciles the manifest BEFORE recording the worker: a manifest
// refused by a fence must not leave a healthy-looking worker behind.
func TestRegisterReconcilesBeforeRecordingWorker(t *testing.T) {
	repo := newFakeRepo()
	svc := NewService(repo)
	reg := &fakeRegistry{err: domerr.New(domerr.CodeConflict, "cannot be weakened")}
	svc.SetToolRegistry(reg)
	orgID := uuid.New()
	if _, err := svc.CreatePool(context.Background(), PoolUpsertInput{OrgID: orgID, Name: "acme"}); err != nil {
		t.Fatalf("create pool: %v", err)
	}

	_, err := svc.Register(context.Background(), RegisterInput{
		OrgID: orgID, PoolName: "acme", InstanceID: "w1",
		Tools: []agenttool.ManifestTool{{Name: "t", SideEffect: agenttool.ReadOnly}},
	})
	if err == nil {
		t.Fatal("registration succeeded despite a refused manifest")
	}
	if len(repo.workers) != 0 {
		t.Fatal("a worker was recorded even though its manifest was refused")
	}
}

// A pool still backing tools cannot be deleted — the FK is ON DELETE RESTRICT,
// but this is a SOFT delete, which the FK cannot see.
func TestDeletePoolRefusedWhileToolsExist(t *testing.T) {
	repo := newFakeRepo()
	svc := NewService(repo)
	svc.SetToolRegistry(&fakeRegistry{count: 2})
	pool, _ := svc.CreatePool(context.Background(), PoolUpsertInput{OrgID: uuid.New(), Name: "acme"})

	err := svc.DeletePool(context.Background(), pool.ID)
	if err == nil {
		t.Fatal("deleted a pool that still has tools")
	}
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("want CONFLICT, got %v", err)
	}
}
