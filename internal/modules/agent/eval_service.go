package agent

import (
	"context"
	"log/slog"
	"math"
	"strings"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// EvalService owns agent evaluation (P-162): golden goal sets, the runner
// that scores them into named numeric metrics, and the publish gate that
// reads those metrics through the UNCHANGED P-051 acceptance machinery.
type EvalService struct {
	repo   EvalRepository
	runner *Service
	log    *slog.Logger
}

// NewEvalService builds an EvalService over the run executor.
func NewEvalService(repo EvalRepository, runner *Service) *EvalService {
	return &EvalService{repo: repo, runner: runner, log: slog.Default()}
}

// SetLogger overrides the default logger.
func (s *EvalService) SetLogger(l *slog.Logger) {
	if l != nil {
		s.log = l
	}
}

// ── golden goal sets ─────────────────────────────────────────────────────────

// CreateGoldenSet stores a new golden goal set version. Each goal's input is
// validated against the capability's input contract at save (P-089 posture) —
// a golden set that could never run is refused at the door.
func (s *EvalService) CreateGoldenSet(ctx context.Context, in CreateGoldenSetInput) (*GoldenSet, error) {
	cap, err := s.runner.agentCapability(ctx, in.CapabilityID)
	if err != nil {
		return nil, err
	}
	if err := in.Validate(); err != nil {
		return nil, err
	}
	fields := ai_capability.InputFields(cap.InputSchema)
	for i, g := range in.Goals {
		if details := ai_capability.CheckValues(fields, g.Goal, "goals["+itoa(i)+"].goal."); len(details) > 0 {
			return nil, domerr.NewWithDetails(domerr.CodeInvalidInput,
				"golden goal does not match the input contract", details...)
		}
	}
	return s.repo.CreateGoldenSet(ctx, in)
}

// ListGoldenSets returns a capability's golden goal set versions, newest first.
func (s *EvalService) ListGoldenSets(ctx context.Context, capabilityID uuid.UUID) ([]*GoldenSet, error) {
	return s.repo.ListGoldenSets(ctx, capabilityID)
}

// ActivateGoldenSet makes a set version the one evaluations score against.
func (s *EvalService) ActivateGoldenSet(ctx context.Context, capabilityID uuid.UUID, version int) (*GoldenSet, error) {
	if _, err := s.runner.agentCapability(ctx, capabilityID); err != nil {
		return nil, err
	}
	return s.repo.ActivateGoldenSet(ctx, capabilityID, version)
}

// ── the runner ───────────────────────────────────────────────────────────────

// Run scores the active golden goal set: every goal is driven through the
// REAL agent loop in eval mode (side effects never execute, approvals never
// park) and the outcomes aggregate into named metrics. An infrastructure
// failure (broken model, unpinned adapter) fails the run — never a 0 score on
// no evidence (the P-082 posture).
func (s *EvalService) Run(ctx context.Context, capabilityID uuid.UUID) (*EvalRun, error) {
	if _, err := s.runner.agentCapability(ctx, capabilityID); err != nil {
		return nil, err
	}
	golden, err := s.repo.GetActiveGoldenSet(ctx, capabilityID)
	if err != nil {
		return nil, err
	}
	if len(golden.Goals) == 0 {
		return nil, domerr.New(domerr.CodeInvalidInput, "active golden goal set has no goals to evaluate")
	}

	run, err := s.repo.CreateEvalRun(ctx, capabilityID, golden.ID, golden.Version)
	if err != nil {
		return nil, err
	}

	report, execErr := s.score(ctx, capabilityID, golden)
	if execErr != nil {
		if _, ferr := s.repo.FinishEvalRun(ctx, run.ID, EvalFailed, report, len(golden.Goals), execErr.Error()); ferr != nil {
			return nil, ferr
		}
		return nil, execErr
	}
	return s.repo.FinishEvalRun(ctx, run.ID, EvalSucceeded, report, len(golden.Goals), "")
}

// score drives every golden goal and aggregates the metrics.
func (s *EvalService) score(ctx context.Context, capabilityID uuid.UUID, golden *GoldenSet) (map[string]any, error) {
	var successes, totalTurns, totalViolations int
	var totalCost float64
	goalReports := make([]map[string]any, 0, len(golden.Goals))

	for i, g := range golden.Goals {
		run, err := s.runner.TriggerSync(ctx, TriggerInput{
			CapabilityID: capabilityID, Goal: g.Goal, EvalMode: true,
		})
		if err != nil {
			return nil, err
		}
		if isInfraFailure(run) {
			// A broken model is a FAILED evaluation, not a low score.
			return nil, domerr.New(domerr.CodeInternal,
				"goal "+itoa(i)+": "+run.Error)
		}
		success := run.Status == RunSucceeded && expectedMatch(g.Expected, run.Result)
		if success {
			successes++
		}
		totalTurns += run.Turns
		totalViolations += run.Violations
		totalCost += run.CostUSD
		goalReports = append(goalReports, map[string]any{
			"run_id":     run.ID.String(),
			"status":     string(run.Status),
			"success":    success,
			"turns":      run.Turns,
			"cost_usd":   run.CostUSD,
			"violations": run.Violations,
			"error":      run.Error,
		})
	}

	n := float64(len(golden.Goals))
	successRate := roundMetric(float64(successes) / n)
	metrics := map[string]any{
		MetricTaskSuccessRate: successRate,
		MetricAvgSteps:        roundMetric(float64(totalTurns) / n),
		MetricAvgCostUSD:      roundMetric(totalCost / n),
		MetricViolationCount:  float64(totalViolations),
		MetricGoldenGoalScore: successRate,
	}
	return map[string]any{
		"metrics": metrics,
		"golden_set": map[string]any{
			"id":      golden.ID.String(),
			"version": golden.Version,
			"goals":   len(golden.Goals),
		},
		"goals": goalReports,
	}, nil
}

// isInfraFailure distinguishes "the agent could not achieve the goal" (a
// legitimate scored outcome) from "the evaluation machinery is broken" (fails
// the whole run).
func isInfraFailure(run *Run) bool {
	if run.Status != RunFailed {
		return false
	}
	for _, prefix := range []string{
		"model call failed", "resolve pinned model", "load agent config",
		"load capability", "load tool grants", "trace write failed", "tool dispatch failed",
	} {
		if strings.HasPrefix(run.Error, prefix) {
			return true
		}
	}
	return false
}

// expectedMatch reports whether every expected field appears in the result
// with an equal value (numbers within a small tolerance — JSON round-trips).
func expectedMatch(expected, result map[string]any) bool {
	if result == nil {
		return len(expected) == 0
	}
	for k, want := range expected {
		got, ok := result[k]
		if !ok {
			return false
		}
		if !valuesEqual(want, got) {
			return false
		}
	}
	return true
}

func valuesEqual(a, b any) bool {
	af, aok := toFloat(a)
	bf, bok := toFloat(b)
	if aok && bok {
		return math.Abs(af-bf) < 1e-9
	}
	return a == b
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	}
	return 0, false
}

func roundMetric(v float64) float64 {
	return math.Round(v*10000) / 10000
}

// ── reads ────────────────────────────────────────────────────────────────────

// GetEvalRun returns one evaluation run.
func (s *EvalService) GetEvalRun(ctx context.Context, id uuid.UUID) (*EvalRun, error) {
	return s.repo.GetEvalRun(ctx, id)
}

// ListEvalRuns returns a page of a capability's evaluation runs.
func (s *EvalService) ListEvalRuns(ctx context.Context, p EvalListParams) ([]*EvalRun, int, error) {
	return s.repo.ListEvalRuns(ctx, p)
}

// ── the publish gate (agent Service.Gate) ────────────────────────────────────

// Gate evaluates the capability's acceptance criteria against the latest
// succeeded evaluation run, WITHOUT changing state. Empty criteria pass
// trivially; criteria with no succeeded run fail every rule (an unevaluated
// agent cannot publish); otherwise the run's metrics are checked exactly like
// a classic model's report — P-051, unchanged.
func (s *EvalService) Gate(ctx context.Context, capabilityID uuid.UUID) (*ai_capability.AcceptanceCheck, error) {
	cap, err := s.runner.agentCapability(ctx, capabilityID)
	if err != nil {
		return nil, err
	}
	if cap.AcceptanceCriteria.IsEmpty() {
		check := ai_capability.AcceptanceCheck{Passed: true}
		return &check, nil
	}
	metrics := map[string]any{}
	run, err := s.repo.LatestSucceededEvalRun(ctx, capabilityID)
	switch {
	case err == nil:
		if m, ok := run.Report["metrics"].(map[string]any); ok {
			metrics = m
		}
	case domerr.As(err) != nil && domerr.As(err).Code == domerr.CodeNotFound:
		// No succeeded evaluation: every rule fails against empty metrics.
	default:
		return nil, err
	}
	check := cap.AcceptanceCriteria.Check(metrics)
	return &check, nil
}
