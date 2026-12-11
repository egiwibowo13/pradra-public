package toolworker

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/agenttool"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Defaults, all overridable per Service so tests can drive the machinery
// without sleeping for real seconds.
const (
	// DefaultLease is how long a claimed job stays the claimer's. Heartbeats
	// extend it for handlers that legitimately take longer.
	DefaultLease = 60 * time.Second
	// DefaultClaimWait bounds one long-poll. Short enough that a worker's
	// shutdown is prompt, long enough that idle polling is cheap.
	DefaultClaimWait = 30 * time.Second
	// DefaultReadOnlyAttempts is how many times a read_only call may be handed
	// out. Write tools are pinned to 1 — see Invoke.
	DefaultReadOnlyAttempts = 2
	// pollInterval is the fallback wait tick. The in-process waiter map makes
	// completion instant on a single replica; this covers the multi-replica
	// case where the completing process is not the waiting one.
	pollInterval = 200 * time.Millisecond
)

// ToolRegistry is the narrow slice of the tool registry this module needs to
// reconcile a worker's manifest. Implemented by *agenttool.Service.
type ToolRegistry interface {
	RegisterManifest(ctx context.Context, in agenttool.RegisterManifestInput) (*agenttool.RegisterResult, error)
	CountByPool(ctx context.Context, poolID uuid.UUID) (int, error)
}

// Metrics publishes queue signals. Optional.
type Metrics interface {
	JobFinished(pool, status string, seconds float64)
	QueueDepth(pool string, depth int)
	WorkersConnected(pool string, n int)
}

// Service owns pools, connected workers, and the job queue.
type Service struct {
	repo  Repository
	tools ToolRegistry
	log   *slog.Logger
	mx    Metrics

	lease     time.Duration
	claimWait time.Duration

	// waiters lets a completing request wake the blocked Invoke in the same
	// process immediately instead of waiting for the next poll tick.
	mu      sync.Mutex
	waiters map[uuid.UUID]chan struct{}
}

// NewService builds a Service. Collaborators are wired with Set*.
func NewService(repo Repository) *Service {
	return &Service{
		repo:      repo,
		log:       slog.Default(),
		lease:     DefaultLease,
		claimWait: DefaultClaimWait,
		waiters:   map[uuid.UUID]chan struct{}{},
	}
}

func (s *Service) SetToolRegistry(t ToolRegistry) { s.tools = t }
func (s *Service) SetMetrics(m Metrics)           { s.mx = m }

// SetLogger overrides the default logger.
func (s *Service) SetLogger(l *slog.Logger) {
	if l != nil {
		s.log = l
	}
}

// SetTimings overrides the lease and long-poll durations (tests, tuning).
func (s *Service) SetTimings(lease, claimWait time.Duration) {
	if lease > 0 {
		s.lease = lease
	}
	if claimWait > 0 {
		s.claimWait = claimWait
	}
}

// ── pools ────────────────────────────────────────────────────────────────────

// CreatePool registers a worker pool.
func (s *Service) CreatePool(ctx context.Context, in PoolUpsertInput) (*Pool, error) {
	if err := in.Validate(); err != nil {
		return nil, err
	}
	return s.repo.CreatePool(ctx, in)
}

// GetPool returns one pool.
func (s *Service) GetPool(ctx context.Context, id uuid.UUID) (*Pool, error) {
	return s.repo.GetPool(ctx, id)
}

// ListPools returns an org's pools.
func (s *Service) ListPools(ctx context.Context, orgID uuid.UUID) ([]*Pool, error) {
	return s.repo.ListPools(ctx, orgID)
}

// UpdatePool replaces a pool's settings. The org never changes.
func (s *Service) UpdatePool(ctx context.Context, id uuid.UUID, in PoolUpsertInput) (*Pool, error) {
	existing, err := s.repo.GetPool(ctx, id)
	if err != nil {
		return nil, err
	}
	in.OrgID = existing.OrgID
	if err := in.Validate(); err != nil {
		return nil, err
	}
	return s.repo.UpdatePool(ctx, id, in)
}

// DeletePool refuses while tools still point at the pool. The FK is
// ON DELETE RESTRICT, but this is a SOFT delete, which the FK cannot see — so
// the check has to live here or a soft-deleted pool would leave its tools
// pointing at a row that no longer resolves.
func (s *Service) DeletePool(ctx context.Context, id uuid.UUID) error {
	if s.tools != nil {
		n, err := s.tools.CountByPool(ctx, id)
		if err != nil {
			return err
		}
		if n > 0 {
			return domerr.New(domerr.CodeConflict,
				"worker pool still has registered tools; remove them first")
		}
	}
	return s.repo.DeletePool(ctx, id)
}

// LookupPool resolves a pool id by name within an org. This satisfies
// agenttool.WorkerPoolLookup by shape — only primitives cross, so neither
// module imports the other's types for this seam.
func (s *Service) LookupPool(ctx context.Context, orgID uuid.UUID, name string) (uuid.UUID, error) {
	p, err := s.repo.GetPoolByName(ctx, orgID, name)
	if err != nil {
		return uuid.UUID{}, err
	}
	return p.ID, nil
}

// ── registration ─────────────────────────────────────────────────────────────

// RegisterInput is one worker announcing itself and its tools.
type RegisterInput struct {
	OrgID      uuid.UUID
	PoolName   string
	InstanceID string
	SDKVersion string
	Tools      []agenttool.ManifestTool
	// Descriptors are the product's app-context types (P-206), reconciled in the
	// same handshake as the tools.
	Descriptors []agenttool.DescriptorInput
	ActorID     *uuid.UUID
}

// RegisterOutput is what the worker gets back.
type RegisterOutput struct {
	PoolID   uuid.UUID                 `json:"pool_id"`
	WorkerID uuid.UUID                 `json:"worker_id"`
	Registry *agenttool.RegisterResult `json:"registry"`
}

// Register records the worker instance and reconciles its manifest into the
// tool registry. Reconciliation runs first: if a manifest is refused by a fence
// (P-200 D2) the worker must not appear healthy and then fail at dispatch.
func (s *Service) Register(ctx context.Context, in RegisterInput) (*RegisterOutput, error) {
	pool, err := s.repo.GetPoolByName(ctx, in.OrgID, in.PoolName)
	if err != nil {
		return nil, err
	}
	if pool.Status != PoolActive {
		return nil, domerr.New(domerr.CodeConflict, "worker pool is disabled")
	}
	if in.InstanceID == "" {
		return nil, domerr.NewWithDetails(domerr.CodeInvalidInput, "invalid worker registration",
			domerr.Detail{Field: "instance_id", Issue: "is required"})
	}
	if s.tools == nil {
		return nil, domerr.New(domerr.CodeInternal, "tool registry is not configured")
	}

	res, err := s.tools.RegisterManifest(ctx, agenttool.RegisterManifestInput{
		OrgID:       in.OrgID,
		PoolID:      pool.ID,
		Pool:        pool.Name,
		Tools:       in.Tools,
		Descriptors: in.Descriptors,
		ActorID:     in.ActorID,
	})
	if err != nil {
		return nil, err
	}

	names := make([]string, 0, len(in.Tools))
	for _, t := range in.Tools {
		names = append(names, t.Name)
	}
	w, err := s.repo.UpsertWorker(ctx, pool.ID, in.InstanceID, in.SDKVersion, names)
	if err != nil {
		return nil, err
	}
	if s.mx != nil {
		if workers, err := s.repo.ListWorkers(ctx, pool.ID); err == nil {
			s.mx.WorkersConnected(pool.Name, len(workers))
		}
	}
	return &RegisterOutput{PoolID: pool.ID, WorkerID: w.ID, Registry: res}, nil
}

// ListWorkers returns the instances currently known for a pool.
func (s *Service) ListWorkers(ctx context.Context, poolID uuid.UUID) ([]*Worker, error) {
	return s.repo.ListWorkers(ctx, poolID)
}

// ── the queue ────────────────────────────────────────────────────────────────

// Invoke satisfies agenttool.ExternalInvoker: enqueue the already-gated call and
// block until a worker answers, the caller's deadline passes, or the job's
// attempts are spent.
//
// Note the error contract. Every return here becomes an OUTCOME for the agent
// loop (agenttool wraps a non-nil error as OutcomeFailed), so "no worker is
// connected" reads to the model as a tool that did not work — not as a crashed
// run. That is deliberate: a missing worker must never take down an agent.
func (s *Service) Invoke(ctx context.Context, call agenttool.ExternalCall) (map[string]any, error) {
	pool, err := s.repo.GetPoolByName(ctx, call.OrgID, call.Pool)
	if err != nil {
		return nil, err
	}
	if pool.Status != PoolActive {
		return nil, domerr.New(domerr.CodeConflict, "worker pool "+call.Pool+" is disabled")
	}

	if call.Principal != nil {
		encoded, err := json.Marshal(call.Principal)
		if err != nil {
			return nil, domerr.New(domerr.CodeInvalidInput, "principal is not encodable")
		}
		if err := ValidatePrincipal(call.Principal, len(encoded)); err != nil {
			return nil, err
		}
	}

	// A write tool gets exactly one attempt. Pradra cannot know whether the
	// side effect landed before the worker died, so re-sending could mean
	// refunding twice.
	attempts := 1
	if call.Retryable {
		attempts = DefaultReadOnlyAttempts
	}

	job, err := s.repo.Enqueue(ctx, &Job{
		PoolID:      pool.ID,
		ToolID:      call.ToolID,
		ToolName:    call.ToolName,
		Args:        call.Args,
		Principal:   call.Principal,
		RunID:       call.RunID,
		MaxAttempts: attempts,
	})
	if err != nil {
		return nil, err
	}

	started := time.Now()
	done, err := s.wait(ctx, job.ID)
	if s.mx != nil {
		status := "failed"
		if err == nil {
			status = "succeeded"
		}
		s.mx.JobFinished(pool.Name, status, time.Since(started).Seconds())
	}
	if err != nil {
		return nil, err
	}
	if done.Error != "" {
		return nil, domerr.New(domerr.CodeInternal, done.Error)
	}
	return done.Result, nil
}

// wait blocks until the job reaches a terminal status. It combines an
// in-process signal (instant on one replica) with a poll tick (correct when the
// completing process is a different replica).
func (s *Service) wait(ctx context.Context, jobID uuid.UUID) (*Job, error) {
	signal := s.register(jobID)
	defer s.unregister(jobID)

	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	for {
		j, err := s.repo.GetJob(ctx, jobID)
		if err != nil {
			return nil, err
		}
		if j.Status.Terminal() {
			return j, nil
		}
		select {
		case <-ctx.Done():
			// The caller (agent loop wall-time guardrail, or a cancelled
			// request) gave up. The job is left alone: a worker already
			// executing it should finish and record its result rather than be
			// orphaned mid-write.
			return nil, domerr.New(domerr.CodeInternal,
				"timed out waiting for a worker to execute "+jobID.String())
		case <-signal:
		case <-ticker.C:
		}
	}
}

func (s *Service) register(jobID uuid.UUID) chan struct{} {
	ch := make(chan struct{}, 1)
	s.mu.Lock()
	s.waiters[jobID] = ch
	s.mu.Unlock()
	return ch
}

func (s *Service) unregister(jobID uuid.UUID) {
	s.mu.Lock()
	delete(s.waiters, jobID)
	s.mu.Unlock()
}

func (s *Service) notify(jobID uuid.UUID) {
	s.mu.Lock()
	ch, ok := s.waiters[jobID]
	s.mu.Unlock()
	if !ok {
		return
	}
	select {
	case ch <- struct{}{}:
	default:
	}
}

// Claim long-polls for the next job in a pool. Returns nil when the wait
// elapsed with an empty queue — the worker simply polls again.
func (s *Service) Claim(ctx context.Context, orgID uuid.UUID, poolName, instanceID string) (*ClaimedJob, error) {
	pool, err := s.repo.GetPoolByName(ctx, orgID, poolName)
	if err != nil {
		return nil, err
	}
	if pool.Status != PoolActive {
		return nil, domerr.New(domerr.CodeConflict, "worker pool is disabled")
	}

	deadline := time.Now().Add(s.claimWait)
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	for {
		job, err := s.repo.Claim(ctx, pool.ID, instanceID, s.lease)
		if err != nil {
			return nil, err
		}
		if job != nil {
			lease := time.Now().Add(s.lease)
			if job.LeaseExpiresAt != nil {
				lease = *job.LeaseExpiresAt
			}
			return &ClaimedJob{
				JobID:          job.ID,
				Tool:           job.ToolName,
				Args:           job.Args,
				Principal:      job.Principal,
				RunID:          job.RunID,
				Attempt:        job.Attempt,
				LeaseExpiresAt: lease,
			}, nil
		}
		if time.Now().After(deadline) {
			return nil, nil
		}
		select {
		case <-ctx.Done():
			return nil, nil // client hung up; not an error
		case <-ticker.C:
		}
	}
}

// Complete records a worker's result and wakes the blocked Invoke.
func (s *Service) Complete(ctx context.Context, jobID uuid.UUID, instanceID string, result map[string]any, errMsg string) error {
	j, err := s.repo.Complete(ctx, jobID, instanceID, result, errMsg)
	if err != nil {
		return err
	}
	s.notify(j.ID)
	return nil
}

// Heartbeat extends a running job's lease.
func (s *Service) Heartbeat(ctx context.Context, jobID uuid.UUID, instanceID string) error {
	return s.repo.Heartbeat(ctx, jobID, instanceID, s.lease)
}

// GetJob returns one job (worker-facing status check and the admin view).
func (s *Service) GetJob(ctx context.Context, id uuid.UUID) (*Job, error) {
	return s.repo.GetJob(ctx, id)
}

// OrgOfPool resolves a pool's org for the HTTP layer's cross-tenant checks.
func (s *Service) OrgOfPool(ctx context.Context, id uuid.UUID) (uuid.UUID, error) {
	p, err := s.repo.GetPool(ctx, id)
	if err != nil {
		return uuid.UUID{}, err
	}
	return p.OrgID, nil
}

// StartReaper sweeps lapsed leases until the returned stop func is called. Same
// shape as workflow/retraining StartScheduler.
func (s *Service) StartReaper() func() {
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		t := time.NewTicker(10 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				s.ReapOnce(ctx)
			}
		}
	}()
	return func() {
		cancel()
		wg.Wait()
	}
}

// ReapOnce runs a single sweep. Exported so a test can drive it without a ticker.
func (s *Service) ReapOnce(ctx context.Context) {
	requeued, failed, err := s.repo.ReapExpired(ctx)
	if err != nil {
		s.log.Warn("toolworker: lease sweep failed", "err", err)
		return
	}
	if requeued > 0 || failed > 0 {
		s.log.Info("toolworker: lease sweep", "requeued", requeued, "failed", failed)
	}
}
