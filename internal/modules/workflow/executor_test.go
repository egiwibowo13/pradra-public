package workflow

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	"github.com/aiforge/aiforge/internal/pkg/queue"
)

// ── in-memory fakes ──────────────────────────────────────────────────────────

type memRepo struct {
	mu        sync.Mutex
	workflows map[uuid.UUID]*Workflow
	versions  map[uuid.UUID]*Version
	runs      map[uuid.UUID]*Run
	steps     map[string]*StepRun // key: runID+"/"+stepKey
}

func newMemRepo() *memRepo {
	return &memRepo{
		workflows: map[uuid.UUID]*Workflow{},
		versions:  map[uuid.UUID]*Version{},
		runs:      map[uuid.UUID]*Run{},
		steps:     map[string]*StepRun{},
	}
}

func (m *memRepo) CreateWithVersion(_ context.Context, w *Workflow, v *Version) (*Workflow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	w.ID = uuid.New()
	w.CreatedAt = time.Now()
	v.ID = uuid.New()
	v.WorkflowID = w.ID
	v.Version = 1
	m.versions[v.ID] = v
	if v.ValidationStatus == Valid {
		w.CurrentVersionID = &v.ID
	}
	w.CurrentVersion = v
	m.workflows[w.ID] = w
	return w, nil
}

func (m *memRepo) AddVersion(_ context.Context, w *Workflow, v *Version) (*Workflow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v.ID = uuid.New()
	v.WorkflowID = w.ID
	m.versions[v.ID] = v
	if v.ValidationStatus == Valid {
		w.CurrentVersionID = &v.ID
	}
	w.CurrentVersion = v
	m.workflows[w.ID] = w
	return w, nil
}

func (m *memRepo) GetWorkflow(_ context.Context, id uuid.UUID) (*Workflow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	w, ok := m.workflows[id]
	if !ok {
		return nil, errNotFound("workflow")
	}
	cp := *w
	if w.CurrentVersionID != nil {
		cp.CurrentVersion = m.versions[*w.CurrentVersionID]
	}
	return &cp, nil
}

func (m *memRepo) GetVersion(_ context.Context, id uuid.UUID) (*Version, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.versions[id]
	if !ok {
		return nil, errNotFound("version")
	}
	return v, nil
}

func (m *memRepo) MarkVersionInvalid(_ context.Context, id uuid.UUID, issues []ValidationIssue) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if v, ok := m.versions[id]; ok {
		v.ValidationStatus = Invalid
		v.ValidationErrors = issues
	}
	return nil
}

func (m *memRepo) ListWorkflows(context.Context, uuid.UUID, int, int) ([]*Workflow, int, error) {
	return nil, 0, nil
}

func (m *memRepo) ListActive(context.Context) ([]*Workflow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []*Workflow{}
	for _, w := range m.workflows {
		if w.Status == WorkflowActive {
			cp := *w
			if w.CurrentVersionID != nil {
				cp.CurrentVersion = m.versions[*w.CurrentVersionID]
			}
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (m *memRepo) ListDue(context.Context, time.Time) ([]*Workflow, error) { return nil, nil }
func (m *memRepo) DeleteWorkflow(context.Context, uuid.UUID) error         { return nil }
func (m *memRepo) TouchSchedule(context.Context, uuid.UUID, time.Time, *time.Time) error {
	return nil
}

func (m *memRepo) CreateRun(_ context.Context, run *Run) (*Run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	run.ID = uuid.New()
	if run.Status == "" {
		run.Status = RunQueued
	}
	run.CreatedAt = time.Now()
	cp := *run
	m.runs[run.ID] = &cp
	return run, nil
}

func (m *memRepo) GetRun(_ context.Context, id uuid.UUID) (*Run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	run, ok := m.runs[id]
	if !ok {
		return nil, errNotFound("run")
	}
	cp := *run
	cp.Steps = m.stepsForLocked(id)
	return &cp, nil
}

func (m *memRepo) UpdateRun(_ context.Context, run *Run) (*Run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *run
	m.runs[run.ID] = &cp
	out := *run
	out.Steps = m.stepsForLocked(run.ID)
	return &out, nil
}

func (m *memRepo) ListRuns(context.Context, RunListParams) ([]*Run, int, error) { return nil, 0, nil }

func (m *memRepo) UpsertStepRun(_ context.Context, sr *StepRun) (*StepRun, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := sr.RunID.String() + "/" + sr.StepKey
	if existing, ok := m.steps[k]; ok {
		sr.ID = existing.ID
		if sr.ApprovedBy == nil {
			sr.ApprovedBy = existing.ApprovedBy
		}
	} else {
		sr.ID = uuid.New()
		sr.CreatedAt = time.Now()
	}
	cp := *sr
	m.steps[k] = &cp
	return sr, nil
}

func (m *memRepo) GetStepRun(_ context.Context, id uuid.UUID) (*StepRun, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, sr := range m.steps {
		if sr.ID == id {
			cp := *sr
			return &cp, nil
		}
	}
	return nil, errNotFound("step run")
}

func (m *memRepo) ListStepRuns(_ context.Context, runID uuid.UUID) ([]*StepRun, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stepsForLocked(runID), nil
}

func (m *memRepo) stepsForLocked(runID uuid.UUID) []*StepRun {
	out := []*StepRun{}
	for _, sr := range m.steps {
		if sr.RunID == runID {
			cp := *sr
			out = append(out, &cp)
		}
	}
	return out
}

func (m *memRepo) ListExpiredApprovals(_ context.Context, now time.Time) ([]*StepRun, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []*StepRun{}
	for _, sr := range m.steps {
		if sr.Status == StepAwaitingApproval && sr.ExpiresAt != nil && !sr.ExpiresAt.After(now) {
			cp := *sr
			out = append(out, &cp)
		}
	}
	return out, nil
}

// errNotFound builds a not-found domain error the module maps to 404.
func errNotFound(what string) error {
	return &domError{code: "not_found", msg: what + " not found"}
}

type domError struct {
	code, msg string
}

func (e *domError) Error() string { return e.code + ": " + e.msg }

// fakeCaps returns one capability contract.
type fakeCaps struct {
	cap *ai_capability.Capability
}

func (f fakeCaps) Get(context.Context, uuid.UUID) (*ai_capability.Capability, error) {
	return f.cap, nil
}

// fakeDeploy always reports the same active deployment.
type fakeDeploy struct {
	ref DeploymentRef
	ok  bool
}

func (f fakeDeploy) ActiveDeployment(context.Context, uuid.UUID) (DeploymentRef, bool, error) {
	return f.ref, f.ok, nil
}

// fakePredictor records calls and returns a scripted result.
type fakePredictor struct {
	mu        sync.Mutex
	calls     int
	failFirst int // fail (retryable) this many times before succeeding
	outputs   map[string]any
}

func (f *fakePredictor) Predict(context.Context, uuid.UUID, map[string]any) (map[string]any, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.calls <= f.failFirst {
		return nil, true, errors.New("MODEL_UNAVAILABLE")
	}
	return f.outputs, false, nil
}

// fakeExternal records the idempotency keys it was called with.
type fakeExternal struct {
	mu   sync.Mutex
	keys []string
}

func (f *fakeExternal) Execute(_ context.Context, _ uuid.UUID, _ map[string]any, key string) (map[string]any, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.keys = append(f.keys, key)
	return map[string]any{"ticket": "WO-1"}, false, nil
}

// noopQueue records nothing and never executes — Trigger publishes to it, and
// the test drives Execute itself, so runs are deterministic.
type noopQueue struct{}

func (noopQueue) Publish(context.Context, string, queue.Message) error { return nil }
func (noopQueue) Subscribe(string, queue.Handler) (func() error, error) {
	return func() error { return nil }, nil
}
func (noopQueue) Close() error { return nil }

// ── helpers ──────────────────────────────────────────────────────────────────

func numberCap() *ai_capability.Capability {
	return &ai_capability.Capability{
		ID: uuid.New(),
		InputSchema: map[string]any{"inputs": []any{
			map[string]any{"name": "x", "type": "number", "required": true},
		}},
		OutputSchema: map[string]any{"outputs": []any{
			map[string]any{"name": "prediction", "type": "number"},
		}},
	}
}

func newTestService(repo Repository, caps CapabilitySource) *Service {
	s := NewService(repo, noopQueue{}, "wf")
	s.SetCapabilitySource(caps)
	s.SetRetryBackoff(0)
	s.SetSweepInterval(0)
	return s
}

// runToCompletion triggers a run and executes it synchronously.
func mustRun(t *testing.T, s *Service, wfID uuid.UUID, input map[string]any) *Run {
	t.Helper()
	run, err := s.Trigger(context.Background(), TriggerInput{
		WorkflowID: wfID, Trigger: RunTriggerAPI, Input: input,
	})
	if err != nil {
		t.Fatalf("trigger: %v", err)
	}
	if err := s.Execute(context.Background(), run.ID); err != nil {
		// A failed run returns the failure as an error; the caller inspects status.
		t.Logf("execute returned: %v", err)
	}
	out, err := s.GetRun(context.Background(), run.ID)
	if err != nil {
		t.Fatalf("get run: %v", err)
	}
	return out
}

// ── tests ────────────────────────────────────────────────────────────────────

func TestPredictThenExternalEndToEnd(t *testing.T) {
	repo := newMemRepo()
	cap := numberCap()
	s := newTestService(repo, fakeCaps{cap: cap})
	s.SetDeploymentResolver(fakeDeploy{ref: DeploymentRef{DeploymentID: uuid.New(), ArtifactRef: "art"}, ok: true})
	s.SetPredictor(&fakePredictor{outputs: map[string]any{"prediction": 0.9}})
	ext := &fakeExternal{}
	s.SetExternalActionExecutor(ext)

	connID := uuid.New()
	def := Definition{
		Start:         "predict",
		TriggerInputs: []FieldDecl{{Name: "x", Type: "number", Required: true}},
		Steps: []Step{
			{Key: "predict", Type: StepCapability, CapabilityID: &cap.ID,
				Inputs: map[string]string{"x": "$trigger.x"}, Next: "act"},
			{Key: "act", Type: StepExternalAction, ConnectorID: &connID,
				Inputs: map[string]string{"score": "$steps.predict.prediction"}},
		},
	}
	wf, err := s.Create(context.Background(), UpsertInput{
		WorkspaceID: uuid.New(), Name: "wo", Definition: def,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	run := mustRun(t, s, wf.ID, map[string]any{"x": 1.0})
	if run.Status != RunSucceeded {
		t.Fatalf("want succeeded, got %s (%s)", run.Status, run.Error)
	}
	if len(ext.keys) != 1 {
		t.Fatalf("external action should have run once, got %d", len(ext.keys))
	}
}

func TestSaveTimeContractMismatchIsRejected(t *testing.T) {
	repo := newMemRepo()
	cap := numberCap()
	s := newTestService(repo, fakeCaps{cap: cap})

	def := Definition{
		Start: "predict",
		Steps: []Step{
			{Key: "predict", Type: StepCapability, CapabilityID: &cap.ID,
				// Required input "x" is not mapped → must fail at save.
				Inputs: map[string]string{}},
		},
	}
	_, err := s.Create(context.Background(), UpsertInput{
		WorkspaceID: uuid.New(), Name: "bad", Definition: def,
	})
	if err == nil {
		t.Fatal("expected save to fail on unmapped required contract input")
	}
}

func TestConditionBranch(t *testing.T) {
	repo := newMemRepo()
	cap := numberCap()
	s := newTestService(repo, fakeCaps{cap: cap})
	s.SetDeploymentResolver(fakeDeploy{ref: DeploymentRef{DeploymentID: uuid.New(), ArtifactRef: "a"}, ok: true})
	s.SetPredictor(&fakePredictor{outputs: map[string]any{"prediction": 0.9}})

	def := Definition{
		Start: "predict",
		Steps: []Step{
			{Key: "predict", Type: StepCapability, CapabilityID: &cap.ID,
				Inputs: map[string]string{"x": "$trigger.x"}, Next: "check"},
			{Key: "check", Type: StepCondition,
				Condition: &Condition{Left: "$steps.predict.prediction", Op: OpGTE, Right: 0.5},
				OnTrue:    "high", OnFalse: "low"},
			{Key: "high", Type: StepTransform, Mapping: map[string]string{"level": "high"}},
			{Key: "low", Type: StepTransform, Mapping: map[string]string{"level": "low"}},
		},
	}
	wf, err := s.Create(context.Background(), UpsertInput{WorkspaceID: uuid.New(), Name: "c", Definition: def})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	run := mustRun(t, s, wf.ID, map[string]any{"x": 1.0})
	if run.Status != RunSucceeded {
		t.Fatalf("want succeeded, got %s (%s)", run.Status, run.Error)
	}
	var high *StepRun
	for _, sr := range run.Steps {
		if sr.StepKey == "high" {
			high = sr
		}
		if sr.StepKey == "low" && sr.Status == StepSucceeded {
			t.Fatal("low branch should not have run for prediction 0.9")
		}
	}
	if high == nil || high.Status != StepSucceeded {
		t.Fatal("high branch should have run")
	}
}

func TestApprovalParkResumeAndIdempotentRetry(t *testing.T) {
	repo := newMemRepo()
	cap := numberCap()
	s := newTestService(repo, fakeCaps{cap: cap})
	s.SetDeploymentResolver(fakeDeploy{ref: DeploymentRef{DeploymentID: uuid.New(), ArtifactRef: "a"}, ok: true})
	// Predictor fails twice (retryable) then succeeds — exercises the per-step
	// capability retry policy.
	s.SetPredictor(&fakePredictor{failFirst: 2, outputs: map[string]any{"prediction": 0.9}})
	ext := &fakeExternal{}
	s.SetExternalActionExecutor(ext)

	connID := uuid.New()
	def := Definition{
		Start: "predict",
		Steps: []Step{
			{Key: "predict", Type: StepCapability, CapabilityID: &cap.ID,
				Inputs: map[string]string{"x": "$trigger.x"}, Next: "approve"},
			{Key: "approve", Type: StepApproval, TTLSeconds: 3600, Next: "act"},
			{Key: "act", Type: StepExternalAction, ConnectorID: &connID, Idempotent: true,
				Inputs: map[string]string{"score": "$steps.predict.prediction"}},
		},
	}
	wf, err := s.Create(context.Background(), UpsertInput{WorkspaceID: uuid.New(), Name: "a", Definition: def})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	// First execution parks at the approval step.
	run, err := s.Trigger(context.Background(), TriggerInput{WorkflowID: wf.ID, Trigger: RunTriggerAPI, Input: map[string]any{"x": 1.0}})
	if err != nil {
		t.Fatalf("trigger: %v", err)
	}
	if err := s.Execute(context.Background(), run.ID); err != nil {
		t.Fatalf("execute: %v", err)
	}
	parked, _ := s.GetRun(context.Background(), run.ID)
	if parked.Status != RunAwaitingApproval {
		t.Fatalf("want awaiting_approval, got %s", parked.Status)
	}
	var approvalStep *StepRun
	for _, sr := range parked.Steps {
		if sr.StepKey == "approve" {
			approvalStep = sr
		}
	}
	if approvalStep == nil || approvalStep.Status != StepAwaitingApproval {
		t.Fatal("approval step should be parked")
	}

	// Approve → resume runs inline in a goroutine; poll for completion.
	approver := uuid.New()
	if _, err := s.Approve(context.Background(), approvalStep.ID, &approver); err != nil {
		t.Fatalf("approve: %v", err)
	}
	done := waitForRun(t, s, run.ID)
	if done.Status != RunSucceeded {
		t.Fatalf("want succeeded after approval, got %s (%s)", done.Status, done.Error)
	}
	// The external action ran exactly once despite the whole run being re-entered
	// after approval — the idempotency key is stable across the resume.
	if len(ext.keys) != 1 {
		t.Fatalf("external action should have run once, got %d: %v", len(ext.keys), ext.keys)
	}
}

func TestApprovalExpiry(t *testing.T) {
	repo := newMemRepo()
	cap := numberCap()
	s := newTestService(repo, fakeCaps{cap: cap})
	s.SetDeploymentResolver(fakeDeploy{ref: DeploymentRef{DeploymentID: uuid.New(), ArtifactRef: "a"}, ok: true})
	s.SetPredictor(&fakePredictor{outputs: map[string]any{"prediction": 0.9}})

	def := Definition{
		Start: "approve",
		Steps: []Step{
			{Key: "approve", Type: StepApproval, TTLSeconds: 1},
		},
	}
	wf, err := s.Create(context.Background(), UpsertInput{WorkspaceID: uuid.New(), Name: "e", Definition: def})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	run, _ := s.Trigger(context.Background(), TriggerInput{WorkflowID: wf.ID, Trigger: RunTriggerAPI})
	if err := s.Execute(context.Background(), run.ID); err != nil {
		t.Fatalf("execute: %v", err)
	}
	// Move the clock past the TTL and sweep.
	s.now = func() time.Time { return time.Now().Add(time.Hour) }
	s.expireApprovals(context.Background())

	out, _ := s.GetRun(context.Background(), run.ID)
	if out.Status != RunExpired {
		t.Fatalf("want expired, got %s", out.Status)
	}
}

// waitForRun polls until a run reaches a terminal state or the deadline passes.
func waitForRun(t *testing.T, s *Service, id uuid.UUID) *Run {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		r, err := s.GetRun(context.Background(), id)
		if err == nil && r.Status.IsTerminal() {
			return r
		}
		time.Sleep(5 * time.Millisecond)
	}
	r, _ := s.GetRun(context.Background(), id)
	return r
}
