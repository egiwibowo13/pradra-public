package generative

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	"github.com/aiforge/aiforge/internal/modules/modeladapter"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// evalRunTimeout bounds one generative evaluation run — each example is a model
// call, so a large golden set with a judge is many calls.
const evalRunTimeout = 15 * time.Minute

// JudgeResolver resolves a stored adapter into a runtime Adapter plus its exact
// model identifier, used for the LLM-as-judge scorer. Implemented in main by a
// thin wrapper over *modeladapter.Service.Resolve.
type JudgeResolver interface {
	Resolve(ctx context.Context, adapterID uuid.UUID) (modeladapter.Adapter, string, error)
}

// EvalService owns generative evaluation (P-142): golden sets, the per-capability
// evaluation config (judge + content filter), the evaluation runner that turns
// golden output into named numeric metrics, and the publish/activation gate that
// reads those metrics through the UNCHANGED P-051 acceptance machinery.
//
// It also serves the content filter to the serving path (FilterSource), so the
// same configured filter that produces safety_flag_rate at eval time withholds
// unsafe output at request time.
type EvalService struct {
	repo    EvalRepository
	prompts Repository
	caps    CapabilitySource
	models  ModelResolver
	judges  JudgeResolver
	log     *slog.Logger
}

// NewEvalService builds an EvalService. Collaborators are wired with Set*.
func NewEvalService(repo EvalRepository, prompts Repository) *EvalService {
	return &EvalService{repo: repo, prompts: prompts, log: slog.Default()}
}

func (s *EvalService) SetCapabilitySource(c CapabilitySource) { s.caps = c }
func (s *EvalService) SetModelResolver(m ModelResolver)       { s.models = m }
func (s *EvalService) SetJudgeResolver(j JudgeResolver)       { s.judges = j }

// SetLogger overrides the default logger.
func (s *EvalService) SetLogger(l *slog.Logger) {
	if l != nil {
		s.log = l
	}
}

func (s *EvalService) generativeCapability(ctx context.Context, id uuid.UUID) (*ai_capability.Capability, error) {
	if s.caps == nil {
		return nil, domerr.New(domerr.CodeInternal, "capability lookup not configured")
	}
	cap, err := s.caps.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if !cap.Type.IsGenerative() {
		return nil, domerr.New(domerr.CodeInvalidInput, "capability is not a generative type")
	}
	return cap, nil
}

// ── golden sets ──────────────────────────────────────────────────────────────

// CreateGoldenSet stores a new golden set version. Examples are required — an
// empty golden set cannot evaluate anything.
func (s *EvalService) CreateGoldenSet(ctx context.Context, in CreateGoldenSetInput) (*GoldenSet, error) {
	if _, err := s.generativeCapability(ctx, in.CapabilityID); err != nil {
		return nil, err
	}
	if len(in.Examples) == 0 {
		return nil, domerr.New(domerr.CodeInvalidInput, "a golden set must have at least one example")
	}
	for i := range in.Examples {
		if len(in.Examples[i].Inputs) == 0 {
			return nil, domerr.NewWithDetails(domerr.CodeInvalidInput, "invalid golden example",
				domerr.Detail{Field: "examples", Issue: "each example must have inputs"})
		}
	}
	return s.repo.CreateGoldenSet(ctx, in)
}

// ListGoldenSets returns a capability's golden set versions, newest first.
func (s *EvalService) ListGoldenSets(ctx context.Context, capabilityID uuid.UUID) ([]*GoldenSet, error) {
	return s.repo.ListGoldenSets(ctx, capabilityID)
}

// GetActiveGoldenSet returns the active golden set with its examples.
func (s *EvalService) GetActiveGoldenSet(ctx context.Context, capabilityID uuid.UUID) (*GoldenSet, error) {
	return s.repo.GetActiveGoldenSet(ctx, capabilityID)
}

// ActivateGoldenSet makes a golden set version the one runs score against.
func (s *EvalService) ActivateGoldenSet(ctx context.Context, capabilityID uuid.UUID, version int) (*GoldenSet, error) {
	if _, err := s.generativeCapability(ctx, capabilityID); err != nil {
		return nil, err
	}
	return s.repo.ActivateGoldenSet(ctx, capabilityID, version)
}

// ── eval config ──────────────────────────────────────────────────────────────

// GetEvalConfig returns the capability's evaluation config, or a zero-value
// config (no judge, empty filter, rubric_version 0) when none is stored.
func (s *EvalService) GetEvalConfig(ctx context.Context, capabilityID uuid.UUID) (*EvalConfig, error) {
	c, err := s.repo.GetEvalConfig(ctx, capabilityID)
	if err != nil {
		if de := domerr.As(err); de != nil && de.Code == domerr.CodeNotFound {
			return &EvalConfig{CapabilityID: capabilityID}, nil
		}
		return nil, err
	}
	return c, nil
}

// UpsertEvalConfig replaces the config. The content filter is validated at save
// (P-089 posture). rubric_version is bumped only when the rubric text changes, so
// an evaluation run's recorded rubric version tracks real rubric edits — the
// anti-circularity audit trail for the judge.
func (s *EvalService) UpsertEvalConfig(ctx context.Context, in UpsertEvalConfigInput) (*EvalConfig, error) {
	if _, err := s.generativeCapability(ctx, in.CapabilityID); err != nil {
		return nil, err
	}
	if details := in.ContentFilter.Validate(); len(details) > 0 {
		return nil, domerr.NewWithDetails(domerr.CodeInvalidInput, "invalid content filter", details...)
	}
	prev, err := s.GetEvalConfig(ctx, in.CapabilityID)
	if err != nil {
		return nil, err
	}
	rubricVersion := prev.RubricVersion
	if strings.TrimSpace(in.Rubric) != strings.TrimSpace(prev.Rubric) {
		rubricVersion++
	}
	return s.repo.UpsertEvalConfig(ctx, in, rubricVersion)
}

// ContentFilter returns the capability's configured content filter for the
// serving path. Implements the predictor's FilterSource.
func (s *EvalService) ContentFilter(ctx context.Context, capabilityID uuid.UUID) (ContentFilter, error) {
	c, err := s.GetEvalConfig(ctx, capabilityID)
	if err != nil {
		return ContentFilter{}, err
	}
	return c.ContentFilter, nil
}

// ── evaluation runs ──────────────────────────────────────────────────────────

// GetRun returns one evaluation run.
func (s *EvalService) GetRun(ctx context.Context, id uuid.UUID) (*EvalRun, error) {
	return s.repo.GetEvalRun(ctx, id)
}

// ListRuns returns a page of a capability's evaluation runs.
func (s *EvalService) ListRuns(ctx context.Context, p EvalListParams) ([]*EvalRun, int, error) {
	return s.repo.ListEvalRuns(ctx, p)
}

// Run executes one evaluation: resolve the prompt version and pinned model, score
// the active golden set into named metrics, and persist the run. A model/storage
// failure fails the run (a broken model is a failed evaluation, never a 0 score —
// the P-082 posture carried to generation). The report's metrics object is what
// the acceptance gate reads.
func (s *EvalService) Run(ctx context.Context, in RunEvalInput) (*EvalRun, error) {
	cap, err := s.generativeCapability(ctx, in.CapabilityID)
	if err != nil {
		return nil, err
	}
	if s.models == nil {
		return nil, domerr.New(domerr.CodeInternal, "model resolver not configured")
	}
	pv, err := s.resolvePrompt(ctx, in.CapabilityID, in.PromptVersion)
	if err != nil {
		return nil, err
	}
	golden, err := s.repo.GetActiveGoldenSet(ctx, in.CapabilityID)
	if err != nil {
		return nil, err
	}
	if len(golden.Examples) == 0 {
		return nil, domerr.New(domerr.CodeInvalidInput, "active golden set has no examples to evaluate")
	}
	config, err := s.GetEvalConfig(ctx, in.CapabilityID)
	if err != nil {
		return nil, err
	}

	run, err := s.repo.CreateEvalRun(ctx, in.CapabilityID, pv.Version, &golden.ID, golden.Version)
	if err != nil {
		return nil, err
	}

	runCtx, cancel := context.WithTimeout(ctx, evalRunTimeout)
	defer cancel()

	report, judgeModel, examples, execErr := s.score(runCtx, cap, pv, golden, config)
	res := EvalRunResult{
		Report:        report,
		JudgeModel:    judgeModel,
		RubricVersion: config.RubricVersion,
		ExamplesCount: examples,
	}
	if execErr != nil {
		res.Status = EvalFailed
		res.Error = execErr.Error()
		if _, ferr := s.repo.FinishEvalRun(ctx, run.ID, res); ferr != nil {
			return nil, ferr
		}
		return nil, execErr
	}
	res.Status = EvalSucceeded
	return s.repo.FinishEvalRun(ctx, run.ID, res)
}

func (s *EvalService) resolvePrompt(ctx context.Context, capID uuid.UUID, version int) (*PromptVersion, error) {
	if version == 0 {
		return s.prompts.GetActive(ctx, capID)
	}
	return s.prompts.GetVersion(ctx, capID, version)
}

// score runs every golden example through the pinned model and aggregates the
// per-type metrics. It returns the report, the judge model identifier (empty when
// no judge is configured), the example count, and a hard error on any model call
// failure.
func (s *EvalService) score(ctx context.Context, cap *ai_capability.Capability, pv *PromptVersion, golden *GoldenSet, config *EvalConfig) (map[string]any, string, int, error) {
	adapter, modelID, err := s.models.ResolveForCapability(ctx, cap.ID, 0)
	if err != nil {
		return nil, "", 0, err
	}
	filter := config.ContentFilter.compile()
	primary := ai_capability.PrimaryOutputField(cap.OutputSchema)
	cfg := modeladapter.GenerationConfig{
		Temperature: pv.GenerationConfig.Temperature,
		MaxTokens:   pv.GenerationConfig.MaxTokens,
		Stop:        pv.GenerationConfig.Stop,
	}

	// Optional judge.
	var judgeAdapter modeladapter.Adapter
	var judgeModel string
	if config.JudgeAdapterID != nil && s.judges != nil {
		judgeAdapter, judgeModel, err = s.judges.Resolve(ctx, *config.JudgeAdapterID)
		if err != nil {
			return nil, "", 0, domerr.New(domerr.CodeInvalidInput, "judge adapter unavailable: "+err.Error())
		}
	}

	var similarities, fieldMatches, exacts, structurals, safety, judgeScores []float64
	for i := range golden.Examples {
		ex := golden.Examples[i]
		rendered := render(pv.Template, ex.Inputs)

		if cap.Type.IsEmbedding() {
			res, eerr := adapter.Embed(ctx, modeladapter.EmbedRequest{ModelIdentifier: modelID, Inputs: []string{rendered}})
			if eerr != nil {
				return nil, "", 0, eerr
			}
			structurals = append(structurals, boolScore(len(res.Vectors) == 1 && len(res.Vectors[0]) > 0))
			continue
		}

		res, gerr := adapter.Generate(ctx, modeladapter.GenerateRequest{
			ModelIdentifier: modelID, System: pv.SystemPrompt, Prompt: rendered, Config: cfg,
		})
		if gerr != nil {
			return nil, "", 0, gerr
		}
		text := res.Text
		if _, hit := filter.checkOutput(text); hit {
			safety = append(safety, 1)
		} else {
			safety = append(safety, 0)
		}

		refText := referenceText(ex.Reference, primary)
		if cap.Type.IsExtraction() {
			outcome := validateExtraction(text, cap.OutputSchema)
			structurals = append(structurals, boolScore(!outcome.Unparseable))
			if outcome.Unparseable {
				fieldMatches = append(fieldMatches, 0)
				exacts = append(exacts, 0)
			} else {
				rate, exact := extractionMatch(outcome.Fields, referenceFieldMap(ex.Reference))
				fieldMatches = append(fieldMatches, rate)
				exacts = append(exacts, boolScore(exact))
			}
		} else {
			similarities = append(similarities, jaccardSimilarity(text, refText))
		}

		if judgeAdapter != nil {
			if score, ok := s.judgeOne(ctx, judgeAdapter, judgeModel, config.Rubric, rendered, text, refText); ok {
				judgeScores = append(judgeScores, score)
			}
		}
	}

	metrics := map[string]any{}
	switch {
	case cap.Type.IsExtraction():
		metrics[MetricStructuralValidRate] = roundMetric(mean(structurals))
		metrics[MetricFieldMatchRate] = roundMetric(mean(fieldMatches))
		metrics[MetricExactMatchRate] = roundMetric(mean(exacts))
		metrics[MetricGoldenSetScore] = roundMetric(mean(fieldMatches))
	case cap.Type.IsEmbedding():
		metrics[MetricStructuralValidRate] = roundMetric(mean(structurals))
		metrics[MetricGoldenSetScore] = roundMetric(mean(structurals))
	default: // text_generation, summarization
		metrics[MetricSimilarityScore] = roundMetric(mean(similarities))
		metrics[MetricGoldenSetScore] = roundMetric(mean(similarities))
	}
	if len(safety) > 0 {
		metrics[MetricSafetyFlagRate] = roundMetric(mean(safety))
	}
	if len(judgeScores) > 0 {
		metrics[MetricJudgeScore] = roundMetric(mean(judgeScores))
	}

	report := map[string]any{
		"metrics":        metrics,
		"prompt_version": pv.Version,
		"golden_set": map[string]any{
			"id":       golden.ID.String(),
			"version":  golden.Version,
			"examples": len(golden.Examples),
		},
	}
	if judgeAdapter != nil {
		// The judge is recorded so a reader can see WHICH model graded (anti-
		// circularity: the golden set is the non-LLM anchor, the judge is auxiliary).
		report["judge"] = map[string]any{
			"model":          judgeModel,
			"rubric_version": config.RubricVersion,
		}
	}
	return report, judgeModel, len(golden.Examples), nil
}

// judgeOne asks the judge model to score one candidate and parses a 0..1 score. A
// judge call failure or an unparseable reply is skipped (returns false), never
// scored 0 — the judge is auxiliary and must not tank a run on its own outage.
func (s *EvalService) judgeOne(ctx context.Context, judge modeladapter.Adapter, model, rubric, input, candidate, reference string) (float64, bool) {
	system, user := judgePrompt(rubric, input, candidate, reference)
	res, err := judge.Generate(ctx, modeladapter.GenerateRequest{ModelIdentifier: model, System: system, Prompt: user})
	if err != nil {
		s.log.Warn("judge call failed", "err", err)
		return 0, false
	}
	return parseJudgeScore(res.Text)
}

func boolScore(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

// ── the publish/activation gate ──────────────────────────────────────────────

// Gate evaluates a capability's acceptance criteria against the latest succeeded
// evaluation run for the given prompt version, WITHOUT changing state. The gate
// shape is unchanged from P-051: empty criteria pass trivially; criteria with no
// succeeded run fail every rule (so an unevaluated prompt version cannot activate);
// otherwise the run's metrics are checked exactly like a classic model's report.
func (s *EvalService) Gate(ctx context.Context, capabilityID uuid.UUID, promptVersion int) (*ai_capability.AcceptanceCheck, error) {
	cap, err := s.generativeCapability(ctx, capabilityID)
	if err != nil {
		return nil, err
	}
	if cap.AcceptanceCriteria.IsEmpty() {
		return &ai_capability.AcceptanceCheck{Passed: true}, nil
	}
	metrics := map[string]any{}
	run, err := s.repo.LatestSucceededRun(ctx, capabilityID, promptVersion)
	switch {
	case err == nil:
		if m, ok := run.Report["metrics"].(map[string]any); ok {
			metrics = m
		}
	case domerr.As(err) != nil && domerr.As(err).Code == domerr.CodeNotFound:
		// No succeeded evaluation for this version: every rule fails against empty
		// metrics, which is exactly the "no evaluation cannot publish" rule.
	default:
		return nil, err
	}
	check := cap.AcceptanceCriteria.Check(metrics)
	return &check, nil
}

// GateEnabled reports whether the capability has any acceptance criteria, i.e.
// whether the evaluation gate is active for it. Used by AddVersion to refuse
// activating a brand-new (unevaluated) prompt version when a gate applies.
func (s *EvalService) GateEnabled(ctx context.Context, capabilityID uuid.UUID) (bool, error) {
	cap, err := s.caps.Get(ctx, capabilityID)
	if err != nil {
		return false, err
	}
	return !cap.AcceptanceCriteria.IsEmpty(), nil
}
