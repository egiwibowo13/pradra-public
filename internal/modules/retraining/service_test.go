package retraining

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// ── fakes ────────────────────────────────────────────────────────────────────

type fakeRepo struct {
	mu       sync.Mutex
	policies map[uuid.UUID]*Policy // by capability
	runs     []*Run
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{policies: map[uuid.UUID]*Policy{}}
}

func (r *fakeRepo) UpsertPolicy(ctx context.Context, in UpsertPolicyInput) (*Policy, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := &Policy{
		ID: uuid.New(), WorkspaceID: in.WorkspaceID, CapabilityID: in.CapabilityID,
		Enabled: in.Enabled, ScheduleEnabled: in.ScheduleEnabled,
		ScheduleIntervalSeconds: in.ScheduleIntervalSeconds,
		DriftEnabled:            in.DriftEnabled, DriftThreshold: in.DriftThreshold,
		MinIntervalSeconds: in.MinIntervalSeconds, MaxAutoPromotions: derefInt(in.MaxAutoPromotions),
		ApprovalMode: in.ApprovalMode,
	}
	r.policies[in.CapabilityID] = p
	return p, nil
}

func (r *fakeRepo) GetPolicy(ctx context.Context, capabilityID uuid.UUID) (*Policy, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.policies[capabilityID]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "retraining policy not found")
	}
	return p, nil
}

func (r *fakeRepo) DeletePolicy(ctx context.Context, capabilityID uuid.UUID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.policies, capabilityID)
	return nil
}

func (r *fakeRepo) ListDuePolicies(ctx context.Context, now time.Time) ([]*Policy, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []*Policy{}
	for _, p := range r.policies {
		if p.Enabled && p.ScheduleEnabled && p.NextRunAt != nil && !p.NextRunAt.After(now) {
			out = append(out, p)
		}
	}
	return out, nil
}

func (r *fakeRepo) ListDriftPolicies(ctx context.Context) ([]*Policy, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []*Policy{}
	for _, p := range r.policies {
		if p.Enabled && p.DriftEnabled {
			out = append(out, p)
		}
	}
	return out, nil
}

func (r *fakeRepo) TouchPolicyRun(ctx context.Context, policyID uuid.UUID, ranAt time.Time, next *time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, p := range r.policies {
		if p.ID == policyID {
			p.LastRunAt = &ranAt
			if next != nil {
				p.NextRunAt = next
			}
		}
	}
	return nil
}

func (r *fakeRepo) CreateRun(ctx context.Context, run *Run) (*Run, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := *run
	cp.ID = uuid.New()
	cp.CreatedAt = time.Now().UTC()
	if cp.Status == "" {
		cp.Status = StatusPending
	}
	r.runs = append(r.runs, &cp)
	out := cp
	return &out, nil
}

func (r *fakeRepo) GetRun(ctx context.Context, id uuid.UUID) (*Run, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, run := range r.runs {
		if run.ID == id {
			cp := *run
			return &cp, nil
		}
	}
	return nil, domerr.New(domerr.CodeNotFound, "retraining run not found")
}

func (r *fakeRepo) UpdateRun(ctx context.Context, run *Run) (*Run, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, existing := range r.runs {
		if existing.ID != run.ID {
			continue
		}
		cp := *run
		// Mirror the DB trigger: finished_at is set exactly when terminal.
		if cp.Status.IsTerminal() && cp.FinishedAt == nil {
			now := time.Now().UTC()
			cp.FinishedAt = &now
		}
		r.runs[i] = &cp
		out := cp
		return &out, nil
	}
	return nil, domerr.New(domerr.CodeNotFound, "retraining run not found")
}

func (r *fakeRepo) ListRuns(ctx context.Context, p RunListParams) ([]*Run, int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []*Run{}
	for _, run := range r.runs {
		if run.CapabilityID == p.CapabilityID {
			out = append(out, run)
		}
	}
	return out, len(out), nil
}

func (r *fakeRepo) LastRunAt(ctx context.Context, capabilityID uuid.UUID) (*time.Time, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var latest *time.Time
	for _, run := range r.runs {
		if run.CapabilityID != capabilityID || run.Status == StatusCancelled {
			continue
		}
		t := run.CreatedAt
		if latest == nil || t.After(*latest) {
			latest = &t
		}
	}
	return latest, nil
}

func (r *fakeRepo) CountAutoPromotionsSince(ctx context.Context, capabilityID uuid.UUID, since time.Time) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, run := range r.runs {
		if run.CapabilityID == capabilityID && run.Status == StatusPromoted &&
			run.ApprovedBy == nil && run.FinishedAt != nil && !run.FinishedAt.Before(since) {
			n++
		}
	}
	return n, nil
}

func (r *fakeRepo) HasActiveRun(ctx context.Context, capabilityID uuid.UUID) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, run := range r.runs {
		if run.CapabilityID != capabilityID {
			continue
		}
		switch run.Status {
		case StatusPending, StatusTraining, StatusEvaluating:
			return true, nil
		}
	}
	return false, nil
}

func (r *fakeRepo) recorded() []*Run {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]*Run(nil), r.runs...)
}

type fakeActiveModel struct {
	ref ModelRef
	err error
}

func (f *fakeActiveModel) ActiveModel(ctx context.Context, id uuid.UUID) (ModelRef, error) {
	return f.ref, f.err
}

type fakeCaps struct {
	cap *ai_capability.Capability
}

func (f *fakeCaps) Get(ctx context.Context, id uuid.UUID) (*ai_capability.Capability, error) {
	return f.cap, nil
}

type fakeFeatureSets struct{ latest uuid.UUID }

func (f *fakeFeatureSets) LatestVersionOf(ctx context.Context, id uuid.UUID) (uuid.UUID, error) {
	return f.latest, nil
}

type fakeTraining struct {
	mu        sync.Mutex
	jobID     uuid.UUID
	submitted int
	params    map[string]any
	fsvID     uuid.UUID
	state     JobState
	submitErr error
}

func (f *fakeTraining) Submit(ctx context.Context, ws, fsv uuid.UUID, algo string, params map[string]any, by *uuid.UUID) (uuid.UUID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.submitErr != nil {
		return uuid.UUID{}, f.submitErr
	}
	f.submitted++
	f.params = params
	f.fsvID = fsv
	return f.jobID, nil
}

func (f *fakeTraining) State(ctx context.Context, id uuid.UUID) (JobState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.state, nil
}

type fakeExperiments struct {
	params      map[string]any
	expID       uuid.UUID
	artifactRef string
	byJobErr    error
}

func (f *fakeExperiments) Params(ctx context.Context, id uuid.UUID) (map[string]any, error) {
	return f.params, nil
}

func (f *fakeExperiments) ByJob(ctx context.Context, jobID uuid.UUID) (uuid.UUID, string, error) {
	if f.byJobErr != nil {
		return uuid.UUID{}, "", f.byJobErr
	}
	return f.expID, f.artifactRef, nil
}

type fakeEvaluations struct {
	jobID   uuid.UUID
	state   JobState
	metrics map[uuid.UUID]map[string]any
}

func (f *fakeEvaluations) Submit(ctx context.Context, ws, modelID uuid.UUID, by *uuid.UUID) (uuid.UUID, error) {
	return f.jobID, nil
}

func (f *fakeEvaluations) State(ctx context.Context, id uuid.UUID) (JobState, error) {
	return f.state, nil
}

func (f *fakeEvaluations) Metrics(ctx context.Context, modelID uuid.UUID) (map[string]any, error) {
	m, ok := f.metrics[modelID]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "no succeeded evaluation report")
	}
	return m, nil
}

type fakeRegistry struct {
	mu        sync.Mutex
	modelID   uuid.UUID
	check     *ai_capability.AcceptanceCheck
	promoted  []uuid.UUID
	promoteFn func() error
}

func (f *fakeRegistry) RegisterCandidate(ctx context.Context, ws, exp, fsv uuid.UUID, name, algo, artifact string, by *uuid.UUID) (uuid.UUID, error) {
	return f.modelID, nil
}

func (f *fakeRegistry) AcceptanceCheck(ctx context.Context, modelID, capID uuid.UUID) (*ai_capability.AcceptanceCheck, error) {
	return f.check, nil
}

func (f *fakeRegistry) Promote(ctx context.Context, modelID, capID uuid.UUID, by *uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.promoteFn != nil {
		if err := f.promoteFn(); err != nil {
			return err
		}
	}
	f.promoted = append(f.promoted, modelID)
	return nil
}

func (f *fakeRegistry) promotions() []uuid.UUID {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]uuid.UUID(nil), f.promoted...)
}

type fakeDrift struct {
	score float64
	at    time.Time
	ok    bool
	err   error
}

func (f *fakeDrift) LatestDatasetDriftScore(ctx context.Context, capID uuid.UUID) (float64, time.Time, bool, error) {
	return f.score, f.at, f.ok, f.err
}

// ── harness ──────────────────────────────────────────────────────────────────

type harness struct {
	svc      *Service
	repo     *fakeRepo
	models   *fakeActiveModel
	caps     *fakeCaps
	train    *fakeTraining
	exps     *fakeExperiments
	evals    *fakeEvaluations
	reg      *fakeRegistry
	drift    *fakeDrift
	capID    uuid.UUID
	activeID uuid.UUID
	candID   uuid.UUID
	now      time.Time
}

// criteria: f1 >= 0.8, so higher f1 is better.
func defaultCriteria() ai_capability.AcceptanceCriteria {
	return ai_capability.AcceptanceCriteria{Rules: []ai_capability.AcceptanceRule{
		{Metric: "f1", Operator: ai_capability.OpGTE, Threshold: 0.8},
	}}
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	capID, activeID, candID := uuid.New(), uuid.New(), uuid.New()
	wsID := uuid.New()

	h := &harness{
		repo: newFakeRepo(),
		models: &fakeActiveModel{ref: ModelRef{
			ID: activeID, WorkspaceID: wsID, Name: "churn-model",
			Algorithm: "lightgbm", FeatureSetVersionID: uuid.New(), ExperimentID: uuid.New(),
		}},
		caps: &fakeCaps{cap: &ai_capability.Capability{
			ID: capID, AcceptanceCriteria: defaultCriteria(),
		}},
		train: &fakeTraining{jobID: uuid.New(), state: JobState{Done: true, Succeeded: true}},
		exps:  &fakeExperiments{params: map[string]any{"num_leaves": 31.0}, expID: uuid.New(), artifactRef: "models/x/artifact.bin"},
		evals: &fakeEvaluations{jobID: uuid.New(), state: JobState{Done: true, Succeeded: true},
			metrics: map[uuid.UUID]map[string]any{
				activeID: {"f1": 0.85},
				candID:   {"f1": 0.90}, // candidate beats active by default
			}},
		reg:      &fakeRegistry{modelID: candID, check: &ai_capability.AcceptanceCheck{Passed: true}},
		drift:    &fakeDrift{},
		capID:    capID,
		activeID: activeID,
		candID:   candID,
		now:      time.Now().UTC(),
	}

	h.svc = NewService(h.repo)
	h.svc.SetActiveModelSource(h.models)
	h.svc.SetCapabilitySource(h.caps)
	h.svc.SetFeatureSetSource(&fakeFeatureSets{latest: uuid.New()})
	h.svc.SetTrainingSource(h.train)
	h.svc.SetExperimentSource(h.exps)
	h.svc.SetEvaluationSource(h.evals)
	h.svc.SetRegistrySource(h.reg)
	h.svc.SetDriftSource(h.drift)
	h.svc.SetPollInterval(time.Millisecond)
	h.svc.now = func() time.Time { return h.now }
	return h
}

// policy installs a policy for the harness capability.
func (h *harness) policy(t *testing.T, mutate func(*UpsertPolicyInput)) *Policy {
	t.Helper()
	in := UpsertPolicyInput{
		WorkspaceID:  h.models.ref.WorkspaceID,
		CapabilityID: h.capID,
		Enabled:      true,
	}
	in.Normalize()
	if mutate != nil {
		mutate(&in)
	}
	p, err := h.svc.UpsertPolicy(context.Background(), in)
	if err != nil {
		t.Fatalf("UpsertPolicy: %v", err)
	}
	return p
}

// runToCompletion triggers and executes synchronously, returning the final run.
// Trigger's own goroutine also calls Execute; running the pipeline by hand from
// a pending run keeps the test deterministic.
func (h *harness) execute(t *testing.T, trigger Trigger) *Run {
	t.Helper()
	run, err := h.repo.CreateRun(context.Background(), &Run{
		WorkspaceID: h.models.ref.WorkspaceID, CapabilityID: h.capID,
		Trigger: trigger, Status: StatusPending,
	})
	if err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	_ = h.svc.Execute(context.Background(), run.ID)
	out, err := h.repo.GetRun(context.Background(), run.ID)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	return out
}

// ── trigger & safety controls ───────────────────────────────────────────────

func TestTrigger_RequiresAnActiveModel(t *testing.T) {
	h := newHarness(t)
	h.models.err = domerr.New(domerr.CodeNotFound, "no active binding")

	_, err := h.svc.Trigger(context.Background(), TriggerInput{CapabilityID: h.capID, Trigger: TriggerManual})
	if err == nil {
		t.Fatal("expected an error: there is nothing to retrain without an active model")
	}
	if len(h.repo.recorded()) != 0 {
		t.Error("a run was recorded for a capability with no active model")
	}
}

// The cooldown is the control that stops a noisy trigger retraining in a loop.
func TestTrigger_CooldownBlocksASecondRun(t *testing.T) {
	h := newHarness(t)
	h.policy(t, func(in *UpsertPolicyInput) { in.MinIntervalSeconds = 3600 })

	first, err := h.svc.Trigger(context.Background(), TriggerInput{CapabilityID: h.capID, Trigger: TriggerManual})
	if err != nil {
		t.Fatalf("first Trigger: %v", err)
	}
	// Finish it so HasActiveRun is not what blocks the second attempt.
	first.Status = StatusRejected
	if _, err := h.repo.UpdateRun(context.Background(), first); err != nil {
		t.Fatal(err)
	}

	h.now = h.now.Add(30 * time.Minute) // still inside the 1h cooldown
	_, err = h.svc.Trigger(context.Background(), TriggerInput{CapabilityID: h.capID, Trigger: TriggerManual})
	if err == nil {
		t.Fatal("expected the cooldown to block the second run")
	}
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("err = %v, want a conflict domain error", err)
	}

	h.now = h.now.Add(31 * time.Minute) // cooldown elapsed
	if _, err := h.svc.Trigger(context.Background(), TriggerInput{CapabilityID: h.capID, Trigger: TriggerManual}); err != nil {
		t.Fatalf("Trigger after the cooldown: %v", err)
	}
}

// A human may force past the cooldown; an automatic trigger may not, otherwise
// the cooldown does not exist for the trigger it was written to restrain.
func TestTrigger_ForceIsManualOnly(t *testing.T) {
	h := newHarness(t)
	h.policy(t, func(in *UpsertPolicyInput) { in.MinIntervalSeconds = 3600 })

	first, _ := h.svc.Trigger(context.Background(), TriggerInput{CapabilityID: h.capID, Trigger: TriggerManual})
	first.Status = StatusRejected
	if _, err := h.repo.UpdateRun(context.Background(), first); err != nil {
		t.Fatal(err)
	}

	if _, err := h.svc.Trigger(context.Background(), TriggerInput{
		CapabilityID: h.capID, Trigger: TriggerDrift, Force: true,
	}); err == nil {
		t.Error("a drift trigger was allowed to force past its own cooldown")
	}

	if _, err := h.svc.Trigger(context.Background(), TriggerInput{
		CapabilityID: h.capID, Trigger: TriggerManual, Force: true,
	}); err != nil {
		t.Errorf("a manual force should skip the cooldown: %v", err)
	}
}

func TestTrigger_OneRunAtATime(t *testing.T) {
	h := newHarness(t)
	h.policy(t, func(in *UpsertPolicyInput) { in.MinIntervalSeconds = 60 })

	if _, err := h.svc.Trigger(context.Background(), TriggerInput{CapabilityID: h.capID, Trigger: TriggerManual}); err != nil {
		t.Fatalf("first Trigger: %v", err)
	}
	h.now = h.now.Add(time.Hour) // past the cooldown; the in-flight run must still block

	_, err := h.svc.Trigger(context.Background(), TriggerInput{CapabilityID: h.capID, Trigger: TriggerManual, Force: true})
	if err == nil {
		t.Fatal("expected a second concurrent run to be refused, even forced")
	}
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("err = %v, want a conflict", err)
	}
}

// A disabled policy turns automation off, but must not remove the manual button.
func TestTrigger_DisabledPolicyStillAllowsManual(t *testing.T) {
	h := newHarness(t)
	h.policy(t, func(in *UpsertPolicyInput) {
		in.Enabled = false
		in.MinIntervalSeconds = 60
	})

	if _, err := h.svc.Trigger(context.Background(), TriggerInput{CapabilityID: h.capID, Trigger: TriggerSchedule}); err == nil {
		t.Error("a disabled policy fired an automatic trigger")
	}
	if _, err := h.svc.Trigger(context.Background(), TriggerInput{CapabilityID: h.capID, Trigger: TriggerManual}); err != nil {
		t.Errorf("a disabled policy must still accept a manual trigger: %v", err)
	}
}

// A capability nobody configured is not an unprotected one.
func TestTrigger_NoPolicyUsesTheDefaultCooldown(t *testing.T) {
	h := newHarness(t)

	first, err := h.svc.Trigger(context.Background(), TriggerInput{CapabilityID: h.capID, Trigger: TriggerManual})
	if err != nil {
		t.Fatalf("Trigger: %v", err)
	}
	first.Status = StatusRejected
	if _, err := h.repo.UpdateRun(context.Background(), first); err != nil {
		t.Fatal(err)
	}

	h.now = h.now.Add(time.Hour) // well inside the 24h default
	if _, err := h.svc.Trigger(context.Background(), TriggerInput{CapabilityID: h.capID, Trigger: TriggerManual}); err == nil {
		t.Error("expected the default cooldown to apply when no policy exists")
	}
}

// ── pipeline & gate ─────────────────────────────────────────────────────────

// The happy path with approval_mode=automatic: train → evaluate → gate → promote.
func TestExecute_AutoPromotesAPassingCandidate(t *testing.T) {
	h := newHarness(t)
	h.policy(t, func(in *UpsertPolicyInput) { in.ApprovalMode = ApprovalAutomatic })

	run := h.execute(t, TriggerManual)

	if run.Status != StatusPromoted {
		t.Fatalf("status = %q (reason %q, error %q), want promoted", run.Status, run.Reason, run.Error)
	}
	if got := h.reg.promotions(); len(got) != 1 || got[0] != h.candID {
		t.Errorf("promotions = %v, want the candidate %s", got, h.candID)
	}
	if run.ModelID == nil || *run.ModelID != h.candID {
		t.Error("run does not record the candidate model")
	}
	if run.FinishedAt == nil {
		t.Error("a terminal run must record finished_at")
	}
}

// Retraining reuses the active model's hyperparameters and the newest version
// of its feature set: it changes the data, not the configuration.
func TestExecute_ReusesActiveConfigAndLatestFeatureSetVersion(t *testing.T) {
	h := newHarness(t)
	latest := uuid.New()
	h.svc.SetFeatureSetSource(&fakeFeatureSets{latest: latest})
	h.policy(t, func(in *UpsertPolicyInput) { in.ApprovalMode = ApprovalAutomatic })

	run := h.execute(t, TriggerSchedule)

	if h.train.fsvID != latest {
		t.Errorf("training used feature set version %s, want the latest %s", h.train.fsvID, latest)
	}
	if got := h.train.params["num_leaves"]; got != 31.0 {
		t.Errorf("hyperparams = %v, want the active model's (num_leaves=31)", h.train.params)
	}
	if run.FeatureSetVersionID == nil || *run.FeatureSetVersionID != latest {
		t.Error("run does not pin the feature set version it trained on")
	}
}

// A candidate that fails the acceptance criteria is rejected, never promoted.
func TestExecute_FailingAcceptanceIsRejectedNotPromoted(t *testing.T) {
	h := newHarness(t)
	h.policy(t, func(in *UpsertPolicyInput) { in.ApprovalMode = ApprovalAutomatic })
	h.reg.check = &ai_capability.AcceptanceCheck{
		Passed: false,
		Checks: []ai_capability.AcceptanceRuleResult{
			{Metric: "f1", Passed: false, Reason: "f1 0.4 < 0.8"},
		},
	}

	run := h.execute(t, TriggerDrift)

	if run.Status != StatusRejected {
		t.Fatalf("status = %q, want rejected", run.Status)
	}
	if len(h.reg.promotions()) != 0 {
		t.Fatal("a candidate that failed acceptance was promoted")
	}
	if run.AcceptanceCheck == nil || run.AcceptanceCheck.Passed {
		t.Error("the failing acceptance check was not recorded on the run")
	}
	// A rejection is the gate working, not a pipeline error.
	if run.Error != "" {
		t.Errorf("error = %q, want empty: a rejected candidate is not a failure", run.Error)
	}
}

// docs/17: the candidate must beat the active version, not merely clear the
// threshold — otherwise quality erodes one passing candidate at a time.
func TestExecute_CandidateWorseThanActiveIsRejected(t *testing.T) {
	h := newHarness(t)
	h.policy(t, func(in *UpsertPolicyInput) { in.ApprovalMode = ApprovalAutomatic })
	// Both clear the 0.8 threshold, but the candidate is worse than the active.
	h.evals.metrics[h.activeID] = map[string]any{"f1": 0.95}
	h.evals.metrics[h.candID] = map[string]any{"f1": 0.85}

	run := h.execute(t, TriggerSchedule)

	if run.Status != StatusRejected {
		t.Fatalf("status = %q, want rejected", run.Status)
	}
	if len(h.reg.promotions()) != 0 {
		t.Fatal("a candidate worse than the active model was promoted")
	}
	if run.Reason == "" {
		t.Error("rejection has no reason recorded")
	}
}

// For a "lower is better" metric the comparison must invert.
func TestExecute_ComparisonRespectsMetricDirection(t *testing.T) {
	h := newHarness(t)
	h.caps.cap.AcceptanceCriteria = ai_capability.AcceptanceCriteria{
		Rules: []ai_capability.AcceptanceRule{{Metric: "rmse", Operator: ai_capability.OpLTE, Threshold: 10}},
	}
	h.policy(t, func(in *UpsertPolicyInput) { in.ApprovalMode = ApprovalAutomatic })
	h.evals.metrics[h.activeID] = map[string]any{"rmse": 5.0}
	h.evals.metrics[h.candID] = map[string]any{"rmse": 7.0} // higher rmse is worse

	if run := h.execute(t, TriggerManual); run.Status != StatusRejected {
		t.Fatalf("status = %q, want rejected: rmse 7 is worse than 5", run.Status)
	}

	// Now the candidate improves on rmse.
	h2 := newHarness(t)
	h2.caps.cap.AcceptanceCriteria = ai_capability.AcceptanceCriteria{
		Rules: []ai_capability.AcceptanceRule{{Metric: "rmse", Operator: ai_capability.OpLTE, Threshold: 10}},
	}
	h2.policy(t, func(in *UpsertPolicyInput) { in.ApprovalMode = ApprovalAutomatic })
	h2.evals.metrics[h2.activeID] = map[string]any{"rmse": 5.0}
	h2.evals.metrics[h2.candID] = map[string]any{"rmse": 3.0}

	if run := h2.execute(t, TriggerManual); run.Status != StatusPromoted {
		t.Fatalf("status = %q, want promoted: rmse 3 beats 5", run.Status)
	}
}

// The first retrain of a model that predates evaluation must not be blocked by
// a comparison that cannot be made.
func TestExecute_ActiveWithNoEvaluationSkipsComparison(t *testing.T) {
	h := newHarness(t)
	h.policy(t, func(in *UpsertPolicyInput) { in.ApprovalMode = ApprovalAutomatic })
	delete(h.evals.metrics, h.activeID) // active model was never evaluated

	if run := h.execute(t, TriggerManual); run.Status != StatusPromoted {
		t.Fatalf("status = %q (reason %q), want promoted", run.Status, run.Reason)
	}
}

// With no acceptance criteria there is no defined notion of "better", so the
// comparison is skipped rather than invented — but the gate still passes only
// because Publish itself has nothing to enforce.
func TestExecute_NoCriteriaSkipsComparison(t *testing.T) {
	h := newHarness(t)
	h.caps.cap.AcceptanceCriteria = ai_capability.AcceptanceCriteria{}
	h.policy(t, func(in *UpsertPolicyInput) { in.ApprovalMode = ApprovalAutomatic })
	h.evals.metrics[h.candID] = map[string]any{"f1": 0.1} // worse, but nothing to compare on

	if run := h.execute(t, TriggerManual); run.Status != StatusPromoted {
		t.Fatalf("status = %q, want promoted", run.Status)
	}
}

// approval_required is the default: a passing candidate waits for a human.
func TestExecute_ApprovalRequiredParksTheCandidate(t *testing.T) {
	h := newHarness(t)
	h.policy(t, nil) // Normalize() defaults to approval_required

	run := h.execute(t, TriggerDrift)

	if run.Status != StatusAwaitingApproval {
		t.Fatalf("status = %q, want awaiting_approval", run.Status)
	}
	if len(h.reg.promotions()) != 0 {
		t.Fatal("production changed without an approval")
	}
	if run.FinishedAt != nil {
		t.Error("awaiting_approval is not terminal; finished_at must stay null")
	}
}

// A capability with no policy at all must not auto-promote either.
func TestExecute_NoPolicyDoesNotAutoPromote(t *testing.T) {
	h := newHarness(t)

	run := h.execute(t, TriggerManual)

	if run.Status != StatusAwaitingApproval {
		t.Fatalf("status = %q, want awaiting_approval", run.Status)
	}
	if len(h.reg.promotions()) != 0 {
		t.Fatal("an unconfigured capability auto-promoted a model")
	}
}

// The rolling budget caps automation, and parks the candidate rather than
// discarding it: the work is done, a human can still ship it.
func TestExecute_PromotionBudgetParksTheCandidate(t *testing.T) {
	h := newHarness(t)
	h.policy(t, func(in *UpsertPolicyInput) {
		in.ApprovalMode = ApprovalAutomatic
		one := 1
		in.MaxAutoPromotions = &one
	})

	if run := h.execute(t, TriggerSchedule); run.Status != StatusPromoted {
		t.Fatalf("first run status = %q, want promoted", run.Status)
	}
	second := h.execute(t, TriggerSchedule)

	if second.Status != StatusAwaitingApproval {
		t.Fatalf("second run status = %q, want awaiting_approval (budget spent)", second.Status)
	}
	if got := len(h.reg.promotions()); got != 1 {
		t.Errorf("promotions = %d, want 1: the budget was exceeded", got)
	}
	if second.Reason == "" {
		t.Error("the budget rejection has no reason recorded")
	}
}

// A candidate that would be rejected anyway must not consume the budget.
func TestExecute_RejectedCandidateDoesNotSpendTheBudget(t *testing.T) {
	h := newHarness(t)
	h.policy(t, func(in *UpsertPolicyInput) {
		in.ApprovalMode = ApprovalAutomatic
		one := 1
		in.MaxAutoPromotions = &one
	})
	h.evals.metrics[h.candID] = map[string]any{"f1": 0.81} // passes gate, loses to active 0.85

	if run := h.execute(t, TriggerSchedule); run.Status != StatusRejected {
		t.Fatalf("status = %q, want rejected", run.Status)
	}

	// The budget is untouched, so a good candidate still promotes.
	h.evals.metrics[h.candID] = map[string]any{"f1": 0.99}
	if run := h.execute(t, TriggerSchedule); run.Status != StatusPromoted {
		t.Fatalf("status = %q, want promoted: the budget should not have been spent", run.Status)
	}
}

func TestExecute_TrainingFailureFailsTheRun(t *testing.T) {
	h := newHarness(t)
	h.train.state = JobState{Done: true, Succeeded: false, Error: "runtime OOM"}

	run := h.execute(t, TriggerManual)

	if run.Status != StatusFailed {
		t.Fatalf("status = %q, want failed", run.Status)
	}
	if run.Error == "" {
		t.Error("the failure cause was not recorded")
	}
	if len(h.reg.promotions()) != 0 {
		t.Fatal("a failed training promoted a model")
	}
}

func TestExecute_EvaluationFailureFailsTheRun(t *testing.T) {
	h := newHarness(t)
	h.evals.state = JobState{Done: true, Succeeded: false, Error: "eval crashed"}

	run := h.execute(t, TriggerManual)

	if run.Status != StatusFailed {
		t.Fatalf("status = %q, want failed", run.Status)
	}
	if len(h.reg.promotions()) != 0 {
		t.Fatal("a failed evaluation promoted a model")
	}
}

// Promotion is not the last word: if it errors the run fails loudly rather than
// reporting a promotion that never happened.
func TestExecute_PromotionErrorFailsTheRun(t *testing.T) {
	h := newHarness(t)
	h.policy(t, func(in *UpsertPolicyInput) { in.ApprovalMode = ApprovalAutomatic })
	h.reg.promoteFn = func() error { return errors.New("publish blocked by acceptance criteria") }

	run := h.execute(t, TriggerManual)

	if run.Status != StatusFailed {
		t.Fatalf("status = %q, want failed", run.Status)
	}
	if run.Error == "" {
		t.Error("the promotion failure was not recorded")
	}
}

// ── approval ────────────────────────────────────────────────────────────────

func TestApprove_PromotesAndRecordsTheApprover(t *testing.T) {
	h := newHarness(t)
	h.policy(t, nil)
	parked := h.execute(t, TriggerDrift)
	approver := uuid.New()

	run, err := h.svc.Approve(context.Background(), parked.ID, &approver)
	if err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if run.Status != StatusPromoted {
		t.Fatalf("status = %q, want promoted", run.Status)
	}
	if run.ApprovedBy == nil || *run.ApprovedBy != approver {
		t.Error("the approver was not recorded")
	}
	if got := h.reg.promotions(); len(got) != 1 {
		t.Errorf("promotions = %v, want exactly one", got)
	}
}

// An approved promotion is a human decision, so it must not count against the
// automation budget.
func TestApprove_DoesNotSpendTheAutomationBudget(t *testing.T) {
	h := newHarness(t)
	h.policy(t, func(in *UpsertPolicyInput) {
		one := 1
		in.MaxAutoPromotions = &one
	})
	parked := h.execute(t, TriggerManual)
	approver := uuid.New()
	if _, err := h.svc.Approve(context.Background(), parked.ID, &approver); err != nil {
		t.Fatalf("Approve: %v", err)
	}

	since := h.now.Add(-promotionWindow)
	n, err := h.repo.CountAutoPromotionsSince(context.Background(), h.capID, since)
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("auto promotions counted = %d, want 0: a human approved this one", n)
	}
}

// The stored check can go stale while a run waits: criteria or the report may
// have changed. Approval re-runs the gate rather than trusting the snapshot.
func TestApprove_RechecksAcceptanceAtApprovalTime(t *testing.T) {
	h := newHarness(t)
	h.policy(t, nil)
	parked := h.execute(t, TriggerManual)
	if parked.Status != StatusAwaitingApproval {
		t.Fatalf("setup: status = %q", parked.Status)
	}

	// The capability's criteria were tightened while the run waited.
	h.reg.check = &ai_capability.AcceptanceCheck{
		Passed: false,
		Checks: []ai_capability.AcceptanceRuleResult{{Metric: "f1", Passed: false, Reason: "f1 0.90 < 0.95"}},
	}

	if _, err := h.svc.Approve(context.Background(), parked.ID, nil); err == nil {
		t.Fatal("approval should be blocked when the gate no longer passes")
	}
	if len(h.reg.promotions()) != 0 {
		t.Fatal("a candidate that no longer passes the gate was promoted on approval")
	}
	after, _ := h.repo.GetRun(context.Background(), parked.ID)
	if after.Status != StatusRejected {
		t.Errorf("status = %q, want rejected after a failed re-check", after.Status)
	}
}

func TestApprove_OnlyFromAwaitingApproval(t *testing.T) {
	h := newHarness(t)
	h.policy(t, func(in *UpsertPolicyInput) { in.ApprovalMode = ApprovalAutomatic })
	promoted := h.execute(t, TriggerManual)

	_, err := h.svc.Approve(context.Background(), promoted.ID, nil)
	if err == nil {
		t.Fatal("expected approving an already-promoted run to fail")
	}
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("err = %v, want a conflict", err)
	}
}

func TestReject_DiscardsAParkedCandidate(t *testing.T) {
	h := newHarness(t)
	h.policy(t, nil)
	parked := h.execute(t, TriggerManual)

	run, err := h.svc.Reject(context.Background(), parked.ID, "not shipping over the holidays", nil)
	if err != nil {
		t.Fatalf("Reject: %v", err)
	}
	if run.Status != StatusRejected {
		t.Fatalf("status = %q, want rejected", run.Status)
	}
	if run.Reason != "not shipping over the holidays" {
		t.Errorf("reason = %q, want the caller's", run.Reason)
	}
	if len(h.reg.promotions()) != 0 {
		t.Fatal("a rejected candidate was promoted")
	}
}

// ── scheduler ───────────────────────────────────────────────────────────────

func TestSweep_FiresDueSchedules(t *testing.T) {
	h := newHarness(t)
	p := h.policy(t, func(in *UpsertPolicyInput) {
		in.ScheduleEnabled = true
		secs := int64(3600)
		in.ScheduleIntervalSeconds = &secs
		in.MinIntervalSeconds = 60
	})
	due := h.now.Add(-time.Minute)
	p.NextRunAt = &due

	h.svc.Sweep(context.Background())

	runs := h.repo.recorded()
	if len(runs) != 1 {
		t.Fatalf("recorded %d runs, want 1", len(runs))
	}
	if runs[0].Trigger != TriggerSchedule {
		t.Errorf("trigger = %q, want schedule", runs[0].Trigger)
	}
	// The schedule must move forward, or the sweep refires every tick.
	if p.NextRunAt == nil || !p.NextRunAt.After(h.now) {
		t.Errorf("next_run_at = %v, want it advanced past now", p.NextRunAt)
	}
}

func TestSweep_DriftAboveThresholdFires(t *testing.T) {
	h := newHarness(t)
	h.policy(t, func(in *UpsertPolicyInput) {
		in.DriftEnabled = true
		in.DriftThreshold = 0.25
		in.MinIntervalSeconds = 60
	})
	h.drift.score, h.drift.at, h.drift.ok = 0.4, h.now, true

	h.svc.Sweep(context.Background())

	runs := h.repo.recorded()
	if len(runs) != 1 {
		t.Fatalf("recorded %d runs, want 1", len(runs))
	}
	if runs[0].Trigger != TriggerDrift {
		t.Errorf("trigger = %q, want drift", runs[0].Trigger)
	}
}

func TestSweep_DriftBelowThresholdDoesNotFire(t *testing.T) {
	h := newHarness(t)
	h.policy(t, func(in *UpsertPolicyInput) {
		in.DriftEnabled = true
		in.DriftThreshold = 0.25
		in.MinIntervalSeconds = 60
	})
	h.drift.score, h.drift.at, h.drift.ok = 0.1, h.now, true

	h.svc.Sweep(context.Background())

	if n := len(h.repo.recorded()); n != 0 {
		t.Fatalf("recorded %d runs, want 0: the score is under the threshold", n)
	}
}

// A capability whose drift was never scored is skipped, not assumed healthy and
// not retrained on a phantom signal.
func TestSweep_DriftWithoutASignalDoesNotFire(t *testing.T) {
	h := newHarness(t)
	h.policy(t, func(in *UpsertPolicyInput) {
		in.DriftEnabled = true
		in.MinIntervalSeconds = 60
	})
	h.drift.ok = false

	h.svc.Sweep(context.Background())

	if n := len(h.repo.recorded()); n != 0 {
		t.Fatalf("recorded %d runs, want 0", n)
	}
}

// A drift score older than the last run already fired that run; re-reading it
// must not fire another once the cooldown lapses.
func TestSweep_StaleDriftScoreDoesNotRefire(t *testing.T) {
	h := newHarness(t)
	p := h.policy(t, func(in *UpsertPolicyInput) {
		in.DriftEnabled = true
		in.DriftThreshold = 0.25
		in.MinIntervalSeconds = 60
	})
	lastRun := h.now
	p.LastRunAt = &lastRun
	// The score predates the last run.
	h.drift.score, h.drift.at, h.drift.ok = 0.9, h.now.Add(-time.Hour), true

	h.now = h.now.Add(2 * time.Hour) // cooldown has lapsed
	h.svc.Sweep(context.Background())

	if n := len(h.repo.recorded()); n != 0 {
		t.Fatalf("recorded %d runs, want 0: the drift score is stale evidence", n)
	}
}

func TestScheduler_DisabledWithoutInterval(t *testing.T) {
	h := newHarness(t)
	h.svc.SetSweepInterval(0)
	stop := h.svc.StartScheduler()
	stop() // must not block or panic
	if n := len(h.repo.recorded()); n != 0 {
		t.Error("the scheduler ran with no interval configured")
	}
}

func TestService_NotWiredReturnsUnavailable(t *testing.T) {
	svc := NewService(newFakeRepo())
	_, err := svc.Trigger(context.Background(), TriggerInput{CapabilityID: uuid.New(), Trigger: TriggerManual})
	if !errors.Is(err, ErrRetrainingUnavailable) {
		t.Fatalf("err = %v, want ErrRetrainingUnavailable", err)
	}
}
