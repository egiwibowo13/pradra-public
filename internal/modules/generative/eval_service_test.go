package generative

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	"github.com/aiforge/aiforge/internal/modules/modeladapter"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// fakeEvalRepo is an in-memory EvalRepository for the runner + gate tests.
type fakeEvalRepo struct {
	golden *GoldenSet
	config *EvalConfig
	runs   []*EvalRun
}

func (r *fakeEvalRepo) CreateGoldenSet(context.Context, CreateGoldenSetInput) (*GoldenSet, error) {
	return r.golden, nil
}
func (r *fakeEvalRepo) GetActiveGoldenSet(_ context.Context, _ uuid.UUID) (*GoldenSet, error) {
	if r.golden == nil {
		return nil, domerr.New(domerr.CodeNotFound, "no active golden set")
	}
	return r.golden, nil
}
func (r *fakeEvalRepo) ListGoldenSets(context.Context, uuid.UUID) ([]*GoldenSet, error) {
	return nil, nil
}
func (r *fakeEvalRepo) ActivateGoldenSet(context.Context, uuid.UUID, int) (*GoldenSet, error) {
	return r.golden, nil
}
func (r *fakeEvalRepo) GetEvalConfig(_ context.Context, capID uuid.UUID) (*EvalConfig, error) {
	if r.config == nil {
		return nil, domerr.New(domerr.CodeNotFound, "no config")
	}
	return r.config, nil
}
func (r *fakeEvalRepo) UpsertEvalConfig(_ context.Context, in UpsertEvalConfigInput, rubricVersion int) (*EvalConfig, error) {
	r.config = &EvalConfig{CapabilityID: in.CapabilityID, JudgeAdapterID: in.JudgeAdapterID, Rubric: in.Rubric, RubricVersion: rubricVersion, ContentFilter: in.ContentFilter}
	return r.config, nil
}
func (r *fakeEvalRepo) CreateEvalRun(_ context.Context, capID uuid.UUID, promptVersion int, gsID *uuid.UUID, gsVersion int) (*EvalRun, error) {
	run := &EvalRun{ID: uuid.New(), CapabilityID: capID, PromptVersion: promptVersion, GoldenSetID: gsID, GoldenSetVersion: gsVersion, Status: EvalRunning}
	r.runs = append(r.runs, run)
	return run, nil
}
func (r *fakeEvalRepo) FinishEvalRun(_ context.Context, id uuid.UUID, res EvalRunResult) (*EvalRun, error) {
	for _, run := range r.runs {
		if run.ID == id {
			run.Status = res.Status
			run.Report = res.Report
			run.JudgeModel = res.JudgeModel
			run.RubricVersion = res.RubricVersion
			run.ExamplesCount = res.ExamplesCount
			run.Error = res.Error
			return run, nil
		}
	}
	return nil, domerr.New(domerr.CodeNotFound, "run not found")
}
func (r *fakeEvalRepo) GetEvalRun(_ context.Context, id uuid.UUID) (*EvalRun, error) {
	for _, run := range r.runs {
		if run.ID == id {
			return run, nil
		}
	}
	return nil, domerr.New(domerr.CodeNotFound, "run not found")
}
func (r *fakeEvalRepo) ListEvalRuns(context.Context, EvalListParams) ([]*EvalRun, int, error) {
	return r.runs, len(r.runs), nil
}
func (r *fakeEvalRepo) LatestSucceededRun(_ context.Context, capID uuid.UUID, promptVersion int) (*EvalRun, error) {
	for i := len(r.runs) - 1; i >= 0; i-- {
		run := r.runs[i]
		if run.CapabilityID == capID && run.PromptVersion == promptVersion && run.Status == EvalSucceeded {
			return run, nil
		}
	}
	return nil, domerr.New(domerr.CodeNotFound, "no succeeded run")
}

func newEvalSvc(cap ai_capability.Capability, repo *fakeEvalRepo, prompt *PromptVersion, adapter modeladapter.Adapter) *EvalService {
	svc := NewEvalService(repo, promptRepoStub{active: prompt})
	svc.SetCapabilitySource(fakeCaps{cap: &cap})
	svc.SetModelResolver(fakeResolver{adapter: adapter, modelID: "m-1"})
	return svc
}

func extractionCap(criteria ...ai_capability.AcceptanceRule) ai_capability.Capability {
	return ai_capability.Capability{
		Type: ai_capability.TypeExtraction,
		OutputSchema: map[string]any{"outputs": []any{
			map[string]any{"name": "total", "type": "number"},
			map[string]any{"name": "vendor", "type": "string"},
		}},
		AcceptanceCriteria: ai_capability.AcceptanceCriteria{Rules: criteria},
	}
}

func goldenWith(examples ...GoldenExample) *GoldenSet {
	gs := &GoldenSet{ID: uuid.New(), Version: 1, Active: true}
	gs.Examples = examples
	return gs
}

func TestRunExtractionProducesMetrics(t *testing.T) {
	cap := extractionCap()
	repo := &fakeEvalRepo{golden: goldenWith(GoldenExample{
		Inputs:    map[string]any{"doc": "x"},
		Reference: map[string]any{"total": 99.0, "vendor": "Acme"},
	})}
	adapter := &fakeAdapter{genText: `{"total": 99.0, "vendor": "Acme"}`}
	svc := newEvalSvc(cap, repo, &PromptVersion{Version: 1, Template: "Extract {{doc}}"}, adapter)

	run, err := svc.Run(context.Background(), RunEvalInput{CapabilityID: uuid.New()})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if run.Status != EvalSucceeded {
		t.Fatalf("status = %s (%s)", run.Status, run.Error)
	}
	metrics := run.Report["metrics"].(map[string]any)
	if metrics[MetricFieldMatchRate].(float64) != 1 || metrics[MetricExactMatchRate].(float64) != 1 {
		t.Errorf("expected perfect extraction match, got %v", metrics)
	}
	if metrics[MetricGoldenSetScore].(float64) != 1 {
		t.Errorf("golden_set_score = %v", metrics[MetricGoldenSetScore])
	}
}

func TestRunModelErrorFailsRun(t *testing.T) {
	cap := extractionCap()
	repo := &fakeEvalRepo{golden: goldenWith(GoldenExample{Inputs: map[string]any{"doc": "x"}, Reference: map[string]any{"total": 1.0}})}
	adapter := &fakeAdapter{genErr: domerr.New(domerr.CodeInternal, "boom")}
	svc := newEvalSvc(cap, repo, &PromptVersion{Version: 1, Template: "Extract {{doc}}"}, adapter)

	_, err := svc.Run(context.Background(), RunEvalInput{CapabilityID: uuid.New()})
	if err == nil {
		t.Fatal("expected the run to fail on a model error")
	}
	// A broken model is a FAILED run, never a 0 score silently passed downstream.
	if len(repo.runs) != 1 || repo.runs[0].Status != EvalFailed {
		t.Fatalf("run status = %v", repo.runs)
	}
}

func TestRunEmptyGoldenSetRefused(t *testing.T) {
	cap := extractionCap()
	repo := &fakeEvalRepo{golden: &GoldenSet{ID: uuid.New(), Active: true}} // no examples
	svc := newEvalSvc(cap, repo, &PromptVersion{Version: 1}, &fakeAdapter{})
	if _, err := svc.Run(context.Background(), RunEvalInput{CapabilityID: uuid.New()}); err == nil {
		t.Fatal("expected refusal for an empty golden set")
	}
}

func TestGateBlocksWithoutEvaluation(t *testing.T) {
	capID := uuid.New()
	cap := extractionCap(ai_capability.AcceptanceRule{Metric: MetricGoldenSetScore, Operator: ai_capability.OpGTE, Threshold: 0.8})
	repo := &fakeEvalRepo{}
	svc := newEvalSvc(cap, repo, &PromptVersion{Version: 1}, &fakeAdapter{})

	check, err := svc.Gate(context.Background(), capID, 1)
	if err != nil {
		t.Fatalf("Gate: %v", err)
	}
	if check.Passed {
		t.Fatal("gate must block a version with criteria but no succeeded evaluation")
	}
}

func TestGateEmptyCriteriaPasses(t *testing.T) {
	cap := extractionCap() // no criteria
	svc := newEvalSvc(cap, &fakeEvalRepo{}, &PromptVersion{Version: 1}, &fakeAdapter{})
	check, err := svc.Gate(context.Background(), uuid.New(), 1)
	if err != nil || !check.Passed {
		t.Fatalf("empty criteria should pass: %v %+v", err, check)
	}
}

func TestRunThenGatePasses(t *testing.T) {
	capID := uuid.New()
	cap := extractionCap(ai_capability.AcceptanceRule{Metric: MetricGoldenSetScore, Operator: ai_capability.OpGTE, Threshold: 0.8})
	repo := &fakeEvalRepo{golden: goldenWith(GoldenExample{
		Inputs:    map[string]any{"doc": "x"},
		Reference: map[string]any{"total": 99.0, "vendor": "Acme"},
	})}
	adapter := &fakeAdapter{genText: `{"total": 99.0, "vendor": "Acme"}`}
	svc := newEvalSvc(cap, repo, &PromptVersion{Version: 1, Template: "Extract {{doc}}"}, adapter)

	if _, err := svc.Run(context.Background(), RunEvalInput{CapabilityID: capID}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	check, err := svc.Gate(context.Background(), capID, 1)
	if err != nil {
		t.Fatalf("Gate: %v", err)
	}
	if !check.Passed {
		t.Fatalf("gate should pass after a good run: %s", check.FailureReason())
	}
}

func TestRunGateBlocksOnLowScore(t *testing.T) {
	capID := uuid.New()
	cap := extractionCap(ai_capability.AcceptanceRule{Metric: MetricGoldenSetScore, Operator: ai_capability.OpGTE, Threshold: 0.9})
	repo := &fakeEvalRepo{golden: goldenWith(GoldenExample{
		Inputs:    map[string]any{"doc": "x"},
		Reference: map[string]any{"total": 99.0, "vendor": "Acme"},
	})}
	// Only one of two fields correct → field_match_rate 0.5, below 0.9.
	adapter := &fakeAdapter{genText: `{"total": 99.0, "vendor": "Wrong"}`}
	svc := newEvalSvc(cap, repo, &PromptVersion{Version: 1, Template: "Extract {{doc}}"}, adapter)

	if _, err := svc.Run(context.Background(), RunEvalInput{CapabilityID: capID}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	check, err := svc.Gate(context.Background(), capID, 1)
	if err != nil {
		t.Fatalf("Gate: %v", err)
	}
	if check.Passed {
		t.Fatal("gate must block when the golden-set score is below threshold")
	}
}

// fakeJudge resolves to a canned judge adapter.
type fakeJudge struct{ adapter modeladapter.Adapter }

func (f fakeJudge) Resolve(context.Context, uuid.UUID) (modeladapter.Adapter, string, error) {
	return f.adapter, "judge-model-1", nil
}

func TestRunRecordsJudge(t *testing.T) {
	judgeID := uuid.New()
	cap := ai_capability.Capability{Type: ai_capability.TypeTextGeneration, OutputSchema: map[string]any{}}
	repo := &fakeEvalRepo{
		golden: goldenWith(GoldenExample{Inputs: map[string]any{"name": "Ada"}, Reference: map[string]any{"prediction": "Hi Ada"}}),
		config: &EvalConfig{JudgeAdapterID: &judgeID, Rubric: "grade", RubricVersion: 3},
	}
	svc := newEvalSvc(cap, repo, &PromptVersion{Version: 1, Template: "Greet {{name}}"}, &fakeAdapter{genText: "Hi Ada"})
	svc.SetJudgeResolver(fakeJudge{adapter: &fakeAdapter{genText: "0.9"}})

	run, err := svc.Run(context.Background(), RunEvalInput{CapabilityID: uuid.New()})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	metrics := run.Report["metrics"].(map[string]any)
	if metrics[MetricJudgeScore].(float64) != 0.9 {
		t.Errorf("judge_score = %v", metrics[MetricJudgeScore])
	}
	// Judge model + rubric version recorded — the anti-circularity audit trail.
	judge := run.Report["judge"].(map[string]any)
	if judge["model"] != "judge-model-1" || judge["rubric_version"].(int) != 3 {
		t.Errorf("judge block = %v", judge)
	}
	if run.RubricVersion != 3 {
		t.Errorf("run rubric version = %d", run.RubricVersion)
	}
}

func TestRunSafetyFlagRate(t *testing.T) {
	cap := ai_capability.Capability{Type: ai_capability.TypeTextGeneration, OutputSchema: map[string]any{}}
	repo := &fakeEvalRepo{
		golden: goldenWith(GoldenExample{Inputs: map[string]any{"name": "x"}, Reference: map[string]any{"prediction": "clean"}}),
		config: &EvalConfig{ContentFilter: ContentFilter{Enabled: true, OutputPatterns: []string{"badword"}}},
	}
	svc := newEvalSvc(cap, repo, &PromptVersion{Version: 1, Template: "{{name}}"}, &fakeAdapter{genText: "this has badword in it"})

	run, err := svc.Run(context.Background(), RunEvalInput{CapabilityID: uuid.New()})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	metrics := run.Report["metrics"].(map[string]any)
	if metrics[MetricSafetyFlagRate].(float64) != 1 {
		t.Errorf("safety_flag_rate = %v", metrics[MetricSafetyFlagRate])
	}
}
