package agent

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/agenttool"
	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	"github.com/aiforge/aiforge/internal/modules/modeladapter"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// ── fakes ────────────────────────────────────────────────────────────────────

// memRepo is an in-memory Repository.
type memRepo struct {
	configs map[uuid.UUID]*Config
	runs    map[uuid.UUID]*Run
	steps   map[uuid.UUID][]*Step
}

func newMemRepo() *memRepo {
	return &memRepo{
		configs: map[uuid.UUID]*Config{},
		runs:    map[uuid.UUID]*Run{},
		steps:   map[uuid.UUID][]*Step{},
	}
}

func (m *memRepo) GetConfig(_ context.Context, capID uuid.UUID) (*Config, error) {
	c, ok := m.configs[capID]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "agent config not found")
	}
	cp := *c
	return &cp, nil
}

func (m *memRepo) UpsertConfig(_ context.Context, in UpsertConfigInput) (*Config, error) {
	c := &Config{
		CapabilityID: in.CapabilityID, SystemPrompt: in.SystemPrompt,
		MaxSteps: in.MaxSteps, MaxWallTimeSeconds: in.MaxWallTimeSeconds,
		MaxCostUSDPerRun: in.MaxCostUSDPerRun, MaxCostUSDPerDay: in.MaxCostUSDPerDay,
		MaxToolCostPerRun: in.MaxToolCostPerRun, AllowReversibleWrite: in.AllowReversibleWrite,
		ApprovalTTLSeconds: in.ApprovalTTLSeconds, MemoryEnabled: in.MemoryEnabled,
		MaxToolsPerTurn: in.MaxToolsPerTurn,
	}
	if prev, ok := m.configs[in.CapabilityID]; ok {
		c.Active = prev.Active
	}
	m.configs[in.CapabilityID] = c
	cp := *c
	return &cp, nil
}

func (m *memRepo) SetActive(_ context.Context, capID uuid.UUID, active bool) (*Config, error) {
	c, ok := m.configs[capID]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "agent config not found")
	}
	c.Active = active
	cp := *c
	return &cp, nil
}

func (m *memRepo) CreateRun(_ context.Context, run *Run) (*Run, error) {
	r := *run
	r.ID = uuid.New()
	r.CreatedAt = time.Now().UTC()
	m.runs[r.ID] = &r
	cp := r
	return &cp, nil
}

func (m *memRepo) GetRun(_ context.Context, id uuid.UUID) (*Run, error) {
	r, ok := m.runs[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "agent run not found")
	}
	cp := *r
	cp.Steps = append([]*Step{}, m.steps[id]...)
	return &cp, nil
}

func (m *memRepo) UpdateRun(_ context.Context, run *Run) (*Run, error) {
	stored, ok := m.runs[run.ID]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "agent run not found")
	}
	cp := *run
	cp.Steps = nil
	*stored = cp
	out := *run
	return &out, nil
}

func (m *memRepo) ListRuns(_ context.Context, p RunListParams) ([]*Run, int, error) {
	var out []*Run
	for _, r := range m.runs {
		if r.CapabilityID == p.CapabilityID {
			cp := *r
			out = append(out, &cp)
		}
	}
	return out, len(out), nil
}

func (m *memRepo) CostSince(_ context.Context, capID uuid.UUID, since time.Time) (float64, error) {
	var total float64
	for _, r := range m.runs {
		if r.CapabilityID == capID && !r.CreatedAt.Before(since) {
			total += r.CostUSD
		}
	}
	return total, nil
}

func (m *memRepo) AppendStep(_ context.Context, step *Step) (*Step, error) {
	s := *step
	s.ID = uuid.New()
	s.CreatedAt = time.Now().UTC()
	m.steps[s.RunID] = append(m.steps[s.RunID], &s)
	cp := s
	return &cp, nil
}

func (m *memRepo) UpdateStep(_ context.Context, step *Step) (*Step, error) {
	for _, s := range m.steps[step.RunID] {
		if s.ID == step.ID {
			s.Status, s.Output, s.Error = step.Status, step.Output, step.Error
			s.ApprovedBy, s.ExpiresAt, s.ToolID = step.ApprovedBy, step.ExpiresAt, step.ToolID
			cp := *s
			return &cp, nil
		}
	}
	return nil, domerr.New(domerr.CodeNotFound, "agent step not found")
}

func (m *memRepo) GetStep(_ context.Context, id uuid.UUID) (*Step, error) {
	for _, steps := range m.steps {
		for _, s := range steps {
			if s.ID == id {
				cp := *s
				return &cp, nil
			}
		}
	}
	return nil, domerr.New(domerr.CodeNotFound, "agent step not found")
}

func (m *memRepo) ListExpiredApprovals(_ context.Context, now time.Time) ([]*Step, error) {
	var out []*Step
	for _, steps := range m.steps {
		for _, s := range steps {
			if s.Status == StepAwaitingApproval && s.ExpiresAt != nil && !s.ExpiresAt.After(now) {
				cp := *s
				out = append(out, &cp)
			}
		}
	}
	return out, nil
}

func (m *memRepo) ListPendingApprovals(_ context.Context, wsID uuid.UUID) ([]*PendingApproval, error) {
	var out []*PendingApproval
	for runID, steps := range m.steps {
		run := m.runs[runID]
		if run == nil || run.WorkspaceID != wsID {
			continue
		}
		for _, s := range steps {
			if s.Status == StepAwaitingApproval {
				cp := *s
				out = append(out, &PendingApproval{Step: &cp, RunID: runID,
					CapabilityID: run.CapabilityID, WorkspaceID: run.WorkspaceID, Goal: run.Goal})
			}
		}
	}
	return out, nil
}

func (m *memRepo) HealthStats(_ context.Context, capID uuid.UUID, since time.Time) (HealthStats, error) {
	var st HealthStats
	for id, r := range m.runs {
		if r.CapabilityID != capID || r.EvalMode || !r.Status.IsTerminal() || r.CreatedAt.Before(since) {
			continue
		}
		st.Runs++
		if r.Status == RunSucceeded {
			st.Succeeded++
		}
		st.Violations += r.Violations
		st.TotalCostUSD += r.CostUSD
		st.TotalTurns += r.Turns
		for _, s := range m.steps[id] {
			if s.Status == StepApproved {
				st.ApprovedRuns++
				break
			}
		}
	}
	return st, nil
}

// scriptedAdapter replays a fixed sequence of model replies.
type scriptedAdapter struct {
	replies []string
	calls   int
	usage   modeladapter.TokenUsage

	// The prompts it was actually handed, so a test can assert on what reached
	// the model rather than on what the code intended to send.
	lastSystem string
	lastPrompt string
	systems    []string
	prompts    []string
}

func (a *scriptedAdapter) Provider() modeladapter.Provider { return "test" }

func (a *scriptedAdapter) Generate(_ context.Context, req modeladapter.GenerateRequest) (modeladapter.GenerateResult, error) {
	i := a.calls
	a.calls++
	a.lastSystem, a.lastPrompt = req.System, req.Prompt
	a.systems = append(a.systems, req.System)
	a.prompts = append(a.prompts, req.Prompt)
	reply := a.replies[len(a.replies)-1] // repeat the last reply forever
	if i < len(a.replies) {
		reply = a.replies[i]
	}
	usage := a.usage
	if usage == (modeladapter.TokenUsage{}) {
		usage = modeladapter.TokenUsage{InputTokens: 100, OutputTokens: 20}
	}
	return modeladapter.GenerateResult{ModelIdentifier: "test-model-1", Text: reply, Usage: usage}, nil
}

func (a *scriptedAdapter) Embed(context.Context, modeladapter.EmbedRequest) (modeladapter.EmbedResult, error) {
	return modeladapter.EmbedResult{}, domerr.New(domerr.CodeInternal, "not used")
}

// fakeCaps serves one agent capability.
type fakeCaps struct{ cap *ai_capability.Capability }

func (f fakeCaps) Get(_ context.Context, id uuid.UUID) (*ai_capability.Capability, error) {
	if f.cap == nil || f.cap.ID != id {
		return nil, domerr.New(domerr.CodeNotFound, "capability not found")
	}
	return f.cap, nil
}

type fakeScope struct{ org, ws uuid.UUID }

func (f fakeScope) ScopeOfCapability(context.Context, uuid.UUID) (uuid.UUID, uuid.UUID, error) {
	return f.org, f.ws, nil
}

type fakeModels struct{ adapter modeladapter.Adapter }

func (f fakeModels) ResolveForCapability(context.Context, uuid.UUID, int) (modeladapter.Adapter, string, error) {
	return f.adapter, "test-model-1", nil
}

// fakeDispatcher records dispatch requests and returns scripted outcomes.
type fakeDispatcher struct {
	tools    []*agenttool.Tool
	outcomes map[string]agenttool.DispatchOutcome
	requests []agenttool.DispatchRequest

	// P-206 grounding, staged by the test.
	grounding agenttool.Grounding
	grounded  []agenttool.GroundRequest
}

func (f *fakeDispatcher) Dispatch(_ context.Context, req agenttool.DispatchRequest) (agenttool.DispatchOutcome, error) {
	f.requests = append(f.requests, req)
	if out, ok := f.outcomes[req.ToolName]; ok {
		// Consequential gating mirrors the real dispatcher: an approval flips
		// the scripted approval_required outcome to OK.
		if out.Class == agenttool.OutcomeApprovalRequired && req.ApprovedBy != nil {
			return agenttool.DispatchOutcome{Class: agenttool.OutcomeOK, Tool: out.Tool,
				Output: map[string]any{"done": true}}, nil
		}
		return out, nil
	}
	return agenttool.DispatchOutcome{Class: agenttool.OutcomeNotAllowed,
		Message: "tool " + req.ToolName + " is not granted to this capability"}, nil
}

func (f *fakeDispatcher) GrantedTools(context.Context, uuid.UUID) ([]*agenttool.Tool, error) {
	return f.tools, nil
}

// Ground returns whatever the test staged. The real one runs a prefetch through
// Dispatch; here the block and pins are set directly so the executor's use of
// them can be asserted without a registry.
func (f *fakeDispatcher) Ground(_ context.Context, req agenttool.GroundRequest) agenttool.Grounding {
	f.grounded = append(f.grounded, req)
	return f.grounding
}

// ── scaffolding ──────────────────────────────────────────────────────────────

func agentCap() *ai_capability.Capability {
	return &ai_capability.Capability{
		ID:   uuid.New(),
		Type: ai_capability.TypeAgent,
		InputSchema: map[string]any{"inputs": []any{
			map[string]any{"name": "objective", "type": "string", "required": true},
		}},
		OutputSchema: map[string]any{"outputs": []any{
			map[string]any{"name": "amount", "type": "number", "required": true},
			map[string]any{"name": "summary", "type": "string", "required": true},
		}},
	}
}

type testEnv struct {
	svc  *Service
	repo *memRepo
	caps *ai_capability.Capability
	disp *fakeDispatcher
}

func newTestEnv(t *testing.T, adapter modeladapter.Adapter, disp *fakeDispatcher) *testEnv {
	t.Helper()
	repo := newMemRepo()
	cap := agentCap()
	svc := NewService(repo)
	svc.SetCapabilitySource(fakeCaps{cap: cap})
	svc.SetScopeResolver(fakeScope{org: uuid.New(), ws: uuid.New()})
	svc.SetModelResolver(fakeModels{adapter: adapter})
	svc.SetToolDispatcher(disp)
	// Active config with tight-ish guardrails.
	if _, err := repo.UpsertConfig(context.Background(), UpsertConfigInput{
		CapabilityID: cap.ID, MaxSteps: 6, MaxWallTimeSeconds: 60, ApprovalTTLSeconds: 3600,
	}); err != nil {
		t.Fatalf("seed config: %v", err)
	}
	if _, err := repo.SetActive(context.Background(), cap.ID, true); err != nil {
		t.Fatalf("activate: %v", err)
	}
	return &testEnv{svc: svc, repo: repo, caps: cap, disp: disp}
}

func (e *testEnv) run(t *testing.T, goal map[string]any) *Run {
	t.Helper()
	run, err := e.svc.TriggerSync(context.Background(), TriggerInput{
		CapabilityID: e.caps.ID, Goal: goal,
	})
	if err != nil {
		t.Fatalf("TriggerSync: %v", err)
	}
	return run
}

func goal() map[string]any { return map[string]any{"objective": "count the widgets"} }

func kinds(steps []*Step) []StepKind {
	out := make([]StepKind, 0, len(steps))
	for _, s := range steps {
		out = append(out, s.Kind)
	}
	return out
}

// ── tests ────────────────────────────────────────────────────────────────────

func TestRunConvergesWithVerbatimNumbers(t *testing.T) {
	tool := &agenttool.Tool{ID: uuid.New(), Name: "count", SideEffect: agenttool.ReadOnly, CostWeight: 2}
	disp := &fakeDispatcher{
		tools: []*agenttool.Tool{tool},
		outcomes: map[string]agenttool.DispatchOutcome{
			"count": {Class: agenttool.OutcomeOK, Tool: tool, Output: map[string]any{"amount": 42.0}},
		},
	}
	adapter := &scriptedAdapter{replies: []string{
		`{"action":"plan","plan":"count then summarize"}`,
		`{"action":"tool_call","tool":"count","args":{}}`,
		// The model rounds the number wrong; verbatim copy must pin it to 42.
		`{"action":"finalize","outputs":{"amount":41.9,"summary":"there are 42 widgets"}}`,
	}}
	env := newTestEnv(t, adapter, disp)

	run := env.run(t, goal())
	if run.Status != RunSucceeded {
		t.Fatalf("status = %s (error %q)", run.Status, run.Error)
	}
	if got := run.Result["amount"]; got != 42.0 {
		t.Fatalf("verbatim copy failed: amount = %v, want 42 from the tool", got)
	}
	want := []StepKind{StepPlan, StepToolCall, StepObservation, StepFinalize}
	if len(run.Steps) != len(want) {
		t.Fatalf("trace = %v, want %v", kinds(run.Steps), want)
	}
	for i, k := range want {
		if run.Steps[i].Kind != k {
			t.Fatalf("trace[%d] = %s, want %s", i, run.Steps[i].Kind, k)
		}
	}
	final := run.Steps[3]
	if src, ok := final.Output["verbatim_sources"].(map[string]string); ok {
		if src["amount"] != "tool:count" {
			t.Fatalf("verbatim_sources = %v", src)
		}
	} else if src2, ok := final.Output["verbatim_sources"].(map[string]any); ok {
		if src2["amount"] != "tool:count" {
			t.Fatalf("verbatim_sources = %v", src2)
		}
	} else {
		t.Fatalf("finalize step must record verbatim_sources, got %v", final.Output)
	}
	if run.ToolCostWeight != 2 {
		t.Fatalf("tool cost weight = %v, want 2", run.ToolCostWeight)
	}
	if run.Turns != 3 || run.CostUSD != 0 { // no pricing wired: tokens metered, cost zero
		t.Fatalf("turns=%d cost=%v", run.Turns, run.CostUSD)
	}
}

func TestNonConvergingLoopStoppedByStepBudgetWithTrace(t *testing.T) {
	// The model plans forever and never finalizes.
	adapter := &scriptedAdapter{replies: []string{`{"action":"plan","plan":"think more"}`}}
	env := newTestEnv(t, adapter, &fakeDispatcher{})

	run := env.run(t, goal())
	if run.Status != RunFailed {
		t.Fatalf("status = %s, want failed", run.Status)
	}
	if !strings.Contains(run.Error, "step budget exhausted") {
		t.Fatalf("error = %q, want step-budget stop", run.Error)
	}
	if run.Turns != 6 {
		t.Fatalf("turns = %d, want exactly the budget (6)", run.Turns)
	}
	// The trace survived the stop: every turn recorded.
	if len(run.Steps) != 6 {
		t.Fatalf("trace has %d steps, want 6", len(run.Steps))
	}
}

func TestInvalidModelReplyIsViolationObservation(t *testing.T) {
	adapter := &scriptedAdapter{replies: []string{
		`I think I should probably use a tool for this.`,
		`{"action":"finalize","outputs":{"amount":7,"summary":"done"}}`,
	}}
	env := newTestEnv(t, adapter, &fakeDispatcher{})

	run := env.run(t, goal())
	if run.Status != RunSucceeded {
		t.Fatalf("status = %s (error %q)", run.Status, run.Error)
	}
	if run.Violations != 1 {
		t.Fatalf("violations = %d, want 1", run.Violations)
	}
	if run.Steps[0].Kind != StepObservation || !run.Steps[0].Violation {
		t.Fatalf("first step should be a violation observation, got %+v", run.Steps[0])
	}
}

func TestUngrantedToolIsViolationAndRunAdapts(t *testing.T) {
	adapter := &scriptedAdapter{replies: []string{
		`{"action":"tool_call","tool":"rm_rf","args":{}}`,
		`{"action":"finalize","outputs":{"amount":1,"summary":"gave up on the tool"}}`,
	}}
	env := newTestEnv(t, adapter, &fakeDispatcher{})

	run := env.run(t, goal())
	if run.Status != RunSucceeded {
		t.Fatalf("status = %s (error %q)", run.Status, run.Error)
	}
	if run.Violations != 1 {
		t.Fatalf("violations = %d, want 1", run.Violations)
	}
}

func TestInvalidFinalizeIsRetriedUntilValid(t *testing.T) {
	adapter := &scriptedAdapter{replies: []string{
		`{"action":"finalize","outputs":{"amount":"lots"}}`, // wrong type + missing field
		`{"action":"finalize","outputs":{"amount":3,"summary":"three"}}`,
	}}
	env := newTestEnv(t, adapter, &fakeDispatcher{})

	run := env.run(t, goal())
	if run.Status != RunSucceeded {
		t.Fatalf("status = %s (error %q)", run.Status, run.Error)
	}
	if run.Steps[0].Kind != StepFinalize || run.Steps[0].Status != StepFailed {
		t.Fatalf("first step should be the rejected finalize, got %+v", run.Steps[0])
	}
}

func TestPerRunCostBudgetStopsRun(t *testing.T) {
	adapter := &scriptedAdapter{replies: []string{`{"action":"plan","plan":"loop"}`}}
	disp := &fakeDispatcher{}
	env := newTestEnv(t, adapter, disp)
	// $100 per million input tokens; each turn = 100 input tokens = $0.01.
	env.svc.SetPricingSource(staticPricing{p: modeladapter.Pricing{InputPerMillionUSD: 100}})
	cap := 0.015 // second turn exceeds it
	cfg := env.repo.configs[env.caps.ID]
	cfg.MaxCostUSDPerRun = &cap

	run := env.run(t, goal())
	if run.Status != RunFailed || !strings.Contains(run.Error, "per-run cost budget exhausted") {
		t.Fatalf("status=%s error=%q, want per-run cost stop", run.Status, run.Error)
	}
	if run.Turns != 2 {
		t.Fatalf("turns = %d, want 2 (stop before the third call)", run.Turns)
	}
}

type staticPricing struct{ p modeladapter.Pricing }

func (s staticPricing) PriceForCapability(context.Context, uuid.UUID, int) (modeladapter.Pricing, bool, error) {
	return s.p, true, nil
}

func TestConsequentialParksThenApproveResumes(t *testing.T) {
	tool := &agenttool.Tool{ID: uuid.New(), Name: "create_order", SideEffect: agenttool.Consequential, CostWeight: 5}
	disp := &fakeDispatcher{
		tools: []*agenttool.Tool{tool},
		outcomes: map[string]agenttool.DispatchOutcome{
			"create_order": {Class: agenttool.OutcomeApprovalRequired, Tool: tool,
				Message: "consequential tool create_order requires human approval"},
		},
	}
	adapter := &scriptedAdapter{replies: []string{
		`{"action":"tool_call","tool":"create_order","args":{"sku":"X1"}}`,
		`{"action":"finalize","outputs":{"amount":1,"summary":"order created"}}`,
	}}
	env := newTestEnv(t, adapter, disp)

	run := env.run(t, goal())
	if run.Status != RunAwaitingApproval {
		t.Fatalf("status = %s, want awaiting_approval (error %q)", run.Status, run.Error)
	}
	parked := run.Steps[len(run.Steps)-1]
	if parked.Kind != StepToolCall || parked.Status != StepAwaitingApproval || parked.ExpiresAt == nil {
		t.Fatalf("parked step wrong: %+v", parked)
	}
	// The approval queue shows the exact proposed call.
	pend, err := env.svc.PendingApprovals(context.Background(), run.WorkspaceID)
	if err != nil || len(pend) != 1 || pend[0].Step.ToolName != "create_order" {
		t.Fatalf("PendingApprovals: %v (%v)", pend, err)
	}

	approver := uuid.New()
	if _, err := env.svc.Approve(context.Background(), parked.ID, &approver); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	// The approved dispatch carried the approver for the permission re-check.
	last := disp.requests[len(disp.requests)-1]
	if last.ApprovedBy == nil || *last.ApprovedBy != approver {
		t.Fatal("approved dispatch must carry ApprovedBy for the re-check")
	}
	// Resume happens in the background; poll briefly.
	final := waitTerminal(t, env, run.ID)
	if final.Status != RunSucceeded {
		t.Fatalf("resumed run status = %s (error %q)", final.Status, final.Error)
	}
	if final.ToolCostWeight != 5 {
		t.Fatalf("tool cost weight = %v, want 5", final.ToolCostWeight)
	}
	// Approval recorded on the step.
	for _, s := range final.Steps {
		if s.Kind == StepToolCall && s.ToolName == "create_order" {
			if s.Status != StepApproved || s.ApprovedBy == nil || *s.ApprovedBy != approver {
				t.Fatalf("approval not recorded: %+v", s)
			}
		}
	}
}

func TestRejectFailsRun(t *testing.T) {
	tool := &agenttool.Tool{ID: uuid.New(), Name: "create_order", SideEffect: agenttool.Consequential}
	disp := &fakeDispatcher{
		tools: []*agenttool.Tool{tool},
		outcomes: map[string]agenttool.DispatchOutcome{
			"create_order": {Class: agenttool.OutcomeApprovalRequired, Tool: tool},
		},
	}
	adapter := &scriptedAdapter{replies: []string{`{"action":"tool_call","tool":"create_order","args":{}}`}}
	env := newTestEnv(t, adapter, disp)

	run := env.run(t, goal())
	parked := run.Steps[len(run.Steps)-1]
	by := uuid.New()
	if _, err := env.svc.Reject(context.Background(), parked.ID, "too risky", &by); err != nil {
		t.Fatalf("Reject: %v", err)
	}
	got, _ := env.svc.GetRun(context.Background(), run.ID)
	if got.Status != RunFailed || !strings.Contains(got.Error, "too risky") {
		t.Fatalf("status=%s error=%q", got.Status, got.Error)
	}
	// The consequential tool was never executed: only the initial park dispatch.
	if len(disp.requests) != 1 {
		t.Fatalf("dispatches = %d, want 1 (the parked proposal)", len(disp.requests))
	}
}

func TestApprovalExpirySweep(t *testing.T) {
	tool := &agenttool.Tool{ID: uuid.New(), Name: "create_order", SideEffect: agenttool.Consequential}
	disp := &fakeDispatcher{
		tools: []*agenttool.Tool{tool},
		outcomes: map[string]agenttool.DispatchOutcome{
			"create_order": {Class: agenttool.OutcomeApprovalRequired, Tool: tool},
		},
	}
	adapter := &scriptedAdapter{replies: []string{`{"action":"tool_call","tool":"create_order","args":{}}`}}
	env := newTestEnv(t, adapter, disp)

	run := env.run(t, goal())
	if run.Status != RunAwaitingApproval {
		t.Fatalf("status = %s", run.Status)
	}
	// Move the clock past the TTL and sweep.
	env.svc.now = func() time.Time { return time.Now().UTC().Add(2 * time.Hour) }
	env.svc.Sweep(context.Background())
	got, _ := env.svc.GetRun(context.Background(), run.ID)
	if got.Status != RunExpired {
		t.Fatalf("status = %s, want expired", got.Status)
	}
}

func TestTriggerValidatesGoalAndActiveSwitch(t *testing.T) {
	adapter := &scriptedAdapter{replies: []string{`{"action":"plan","plan":"x"}`}}
	env := newTestEnv(t, adapter, &fakeDispatcher{})

	// Malformed goal never starts a run.
	if _, err := env.svc.Trigger(context.Background(), TriggerInput{
		CapabilityID: env.caps.ID, Goal: map[string]any{"objective": 12},
	}); err == nil {
		t.Fatal("bad goal must be refused")
	}
	// Inactive agent refuses API runs but allows eval runs.
	if _, err := env.repo.SetActive(context.Background(), env.caps.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := env.svc.Trigger(context.Background(), TriggerInput{
		CapabilityID: env.caps.ID, Goal: goal(),
	}); err == nil {
		t.Fatal("inactive agent must refuse API runs")
	}
	if _, err := env.svc.TriggerSync(context.Background(), TriggerInput{
		CapabilityID: env.caps.ID, Goal: goal(), EvalMode: true,
	}); err != nil {
		t.Fatalf("eval run must bypass the active switch: %v", err)
	}
	if adapter.calls == 0 {
		t.Fatal("eval run did not reach the model")
	}
}

func TestEvalModePassesDryRunToDispatch(t *testing.T) {
	tool := &agenttool.Tool{ID: uuid.New(), Name: "write_thing", SideEffect: agenttool.ReversibleWrite}
	disp := &fakeDispatcher{
		tools: []*agenttool.Tool{tool},
		outcomes: map[string]agenttool.DispatchOutcome{
			"write_thing": {Class: agenttool.OutcomeNotExecuted, Tool: tool, Message: "not executed during evaluation"},
		},
	}
	adapter := &scriptedAdapter{replies: []string{
		`{"action":"tool_call","tool":"write_thing","args":{}}`,
		`{"action":"finalize","outputs":{"amount":0,"summary":"eval"}}`,
	}}
	env := newTestEnv(t, adapter, disp)

	run, err := env.svc.TriggerSync(context.Background(), TriggerInput{
		CapabilityID: env.caps.ID, Goal: goal(), EvalMode: true,
	})
	if err != nil {
		t.Fatalf("TriggerSync: %v", err)
	}
	if !disp.requests[0].DryRun {
		t.Fatal("eval run must dispatch with DryRun")
	}
	if run.Violations != 0 {
		t.Fatalf("a dry-run skip must not count as a violation, got %d", run.Violations)
	}
}

func waitTerminal(t *testing.T, env *testEnv, runID uuid.UUID) *Run {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		run, err := env.svc.GetRun(context.Background(), runID)
		if err != nil {
			t.Fatalf("GetRun: %v", err)
		}
		if run.Status.IsTerminal() {
			return run
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("run did not reach a terminal state in time")
	return nil
}
