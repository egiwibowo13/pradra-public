package agent

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// memEvalRepo is an in-memory EvalRepository.
type memEvalRepo struct {
	sets map[uuid.UUID][]*GoldenSet
	runs map[uuid.UUID]*EvalRun
}

func newMemEvalRepo() *memEvalRepo {
	return &memEvalRepo{sets: map[uuid.UUID][]*GoldenSet{}, runs: map[uuid.UUID]*EvalRun{}}
}

func (m *memEvalRepo) CreateGoldenSet(_ context.Context, in CreateGoldenSetInput) (*GoldenSet, error) {
	sets := m.sets[in.CapabilityID]
	if in.Activate {
		for _, s := range sets {
			s.Active = false
		}
	}
	g := &GoldenSet{ID: uuid.New(), CapabilityID: in.CapabilityID, Version: len(sets) + 1,
		Description: in.Description, Goals: in.Goals, Active: in.Activate}
	m.sets[in.CapabilityID] = append(sets, g)
	return g, nil
}

func (m *memEvalRepo) ListGoldenSets(_ context.Context, capID uuid.UUID) ([]*GoldenSet, error) {
	return m.sets[capID], nil
}

func (m *memEvalRepo) GetActiveGoldenSet(_ context.Context, capID uuid.UUID) (*GoldenSet, error) {
	for _, s := range m.sets[capID] {
		if s.Active {
			return s, nil
		}
	}
	return nil, domerr.New(domerr.CodeNotFound, "capability has no active golden goal set")
}

func (m *memEvalRepo) ActivateGoldenSet(_ context.Context, capID uuid.UUID, version int) (*GoldenSet, error) {
	var target *GoldenSet
	for _, s := range m.sets[capID] {
		if s.Version == version {
			target = s
		}
	}
	if target == nil {
		return nil, domerr.New(domerr.CodeNotFound, "golden goal set version not found")
	}
	for _, s := range m.sets[capID] {
		s.Active = false
	}
	target.Active = true
	return target, nil
}

func (m *memEvalRepo) CreateEvalRun(_ context.Context, capID, setID uuid.UUID, setVersion int) (*EvalRun, error) {
	e := &EvalRun{ID: uuid.New(), CapabilityID: capID, GoldenSetID: setID,
		GoldenSetVersion: setVersion, Status: EvalRunning, CreatedAt: time.Now().UTC()}
	m.runs[e.ID] = e
	return e, nil
}

func (m *memEvalRepo) FinishEvalRun(_ context.Context, id uuid.UUID, status EvalStatus, report map[string]any, goals int, errMsg string) (*EvalRun, error) {
	e, ok := m.runs[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "evaluation run not found")
	}
	now := time.Now().UTC()
	e.Status, e.Report, e.GoalsCount, e.Error, e.FinishedAt = status, report, goals, errMsg, &now
	return e, nil
}

func (m *memEvalRepo) GetEvalRun(_ context.Context, id uuid.UUID) (*EvalRun, error) {
	e, ok := m.runs[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "evaluation run not found")
	}
	return e, nil
}

func (m *memEvalRepo) ListEvalRuns(_ context.Context, p EvalListParams) ([]*EvalRun, int, error) {
	var out []*EvalRun
	for _, e := range m.runs {
		if e.CapabilityID == p.CapabilityID {
			out = append(out, e)
		}
	}
	return out, len(out), nil
}

func (m *memEvalRepo) LatestSucceededEvalRun(_ context.Context, capID uuid.UUID) (*EvalRun, error) {
	var latest *EvalRun
	for _, e := range m.runs {
		if e.CapabilityID == capID && e.Status == EvalSucceeded {
			if latest == nil || e.CreatedAt.After(latest.CreatedAt) {
				latest = e
			}
		}
	}
	if latest == nil {
		return nil, domerr.New(domerr.CodeNotFound, "no succeeded evaluation run")
	}
	return latest, nil
}

// evalEnv wires an EvalService over the real loop with a scripted adapter.
func evalEnv(t *testing.T, adapter *scriptedAdapter) (*EvalService, *testEnv, *memEvalRepo) {
	t.Helper()
	env := newTestEnv(t, adapter, &fakeDispatcher{})
	evalRepo := newMemEvalRepo()
	eval := NewEvalService(evalRepo, env.svc)
	return eval, env, evalRepo
}

func TestEvalRunScoresGoldenGoals(t *testing.T) {
	// Two goals through the same script: the loop finalizes {"amount":42,...}
	// every run. Goal 1 expects 42 (success), goal 2 expects 99 (failure).
	adapter := &scriptedAdapter{replies: []string{
		`{"action":"finalize","outputs":{"amount":42,"summary":"done"}}`,
	}}
	eval, env, _ := evalEnv(t, adapter)

	if _, err := eval.CreateGoldenSet(context.Background(), CreateGoldenSetInput{
		CapabilityID: env.caps.ID,
		Goals: []GoldenGoal{
			{Goal: goal(), Expected: map[string]any{"amount": 42.0}},
			{Goal: goal(), Expected: map[string]any{"amount": 99.0}},
		},
		Activate: true,
	}); err != nil {
		t.Fatalf("CreateGoldenSet: %v", err)
	}

	run, err := eval.Run(context.Background(), env.caps.ID)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if run.Status != EvalSucceeded {
		t.Fatalf("status = %s (error %q)", run.Status, run.Error)
	}
	metrics := run.Report["metrics"].(map[string]any)
	if metrics[MetricTaskSuccessRate] != 0.5 || metrics[MetricGoldenGoalScore] != 0.5 {
		t.Fatalf("metrics = %v, want success rate 0.5", metrics)
	}
	if metrics[MetricViolationCount] != 0.0 {
		t.Fatalf("violation_count = %v", metrics[MetricViolationCount])
	}
	if metrics[MetricAvgSteps] != 1.0 {
		t.Fatalf("avg_steps = %v, want 1", metrics[MetricAvgSteps])
	}
}

func TestGoldenSetValidatedAgainstContract(t *testing.T) {
	adapter := &scriptedAdapter{replies: []string{`{"action":"plan","plan":"x"}`}}
	eval, env, _ := evalEnv(t, adapter)

	_, err := eval.CreateGoldenSet(context.Background(), CreateGoldenSetInput{
		CapabilityID: env.caps.ID,
		Goals: []GoldenGoal{
			{Goal: map[string]any{"objective": 5}, Expected: map[string]any{"amount": 1.0}},
		},
	})
	if err == nil {
		t.Fatal("goal violating the input contract must be refused at save")
	}
	if _, err := eval.CreateGoldenSet(context.Background(), CreateGoldenSetInput{
		CapabilityID: env.caps.ID, Goals: nil,
	}); err == nil {
		t.Fatal("empty golden set must be refused")
	}
}

func TestGateBlocksUnevaluatedAndFailingAgent(t *testing.T) {
	adapter := &scriptedAdapter{replies: []string{
		`{"action":"finalize","outputs":{"amount":42,"summary":"done"}}`,
	}}
	eval, env, _ := evalEnv(t, adapter)
	env.svc.SetGate(eval)

	// Criteria demand a high success rate.
	env.caps.AcceptanceCriteria = ai_capability.AcceptanceCriteria{Rules: []ai_capability.AcceptanceRule{
		{Metric: MetricTaskSuccessRate, Operator: ">=", Threshold: 0.9},
	}}

	// Unevaluated agent cannot activate.
	if _, err := env.svc.Activate(context.Background(), env.caps.ID); err == nil {
		t.Fatal("unevaluated agent must not activate")
	}

	// A failing evaluation (expected 99, agent produces 42 → 0.0) still blocks.
	if _, err := eval.CreateGoldenSet(context.Background(), CreateGoldenSetInput{
		CapabilityID: env.caps.ID,
		Goals:        []GoldenGoal{{Goal: goal(), Expected: map[string]any{"amount": 99.0}}},
		Activate:     true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := eval.Run(context.Background(), env.caps.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := env.svc.Activate(context.Background(), env.caps.ID); err == nil {
		t.Fatal("agent failing its golden goal set must not activate (publish)")
	}

	// A passing evaluation activates.
	if _, err := eval.CreateGoldenSet(context.Background(), CreateGoldenSetInput{
		CapabilityID: env.caps.ID,
		Goals:        []GoldenGoal{{Goal: goal(), Expected: map[string]any{"amount": 42.0}}},
		Activate:     true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := eval.Run(context.Background(), env.caps.ID); err != nil {
		t.Fatal(err)
	}
	cfg, err := env.svc.Activate(context.Background(), env.caps.ID)
	if err != nil {
		t.Fatalf("Activate after passing eval: %v", err)
	}
	if !cfg.Active {
		t.Fatal("config should be active")
	}
}

func TestHealthInsufficientEvidence(t *testing.T) {
	adapter := &scriptedAdapter{replies: []string{
		`{"action":"finalize","outputs":{"amount":1,"summary":"ok"}}`,
	}}
	env := newTestEnv(t, adapter, &fakeDispatcher{})

	// Fewer runs than the evidence floor.
	for i := 0; i < 2; i++ {
		env.run(t, goal())
	}
	h, err := env.svc.Health(context.Background(), env.caps.ID, 24)
	if err != nil {
		t.Fatalf("Health: %v", err)
	}
	if h.Status != "insufficient_evidence" || h.SuccessRate != nil {
		t.Fatalf("sparse traffic must not assert health: %+v", h)
	}

	for i := 0; i < 4; i++ {
		env.run(t, goal())
	}
	h, err = env.svc.Health(context.Background(), env.caps.ID, 24)
	if err != nil {
		t.Fatalf("Health: %v", err)
	}
	if h.Status != "ok" || h.SuccessRate == nil || *h.SuccessRate != 1.0 {
		t.Fatalf("health = %+v, want ok with success 1.0", h)
	}
}
