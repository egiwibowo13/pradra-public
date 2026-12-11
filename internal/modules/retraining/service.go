package retraining

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

const (
	// pollInterval is how often a submitted training/evaluation job is checked.
	pollInterval = 2 * time.Second

	// trainingTimeout and evaluationTimeout bound a stage. A run that outlives
	// its stage is marked failed rather than left in `training` forever, so the
	// capability's automation is never wedged by one lost job.
	trainingTimeout   = 2 * time.Hour
	evaluationTimeout = 30 * time.Minute

	// promotionWindow is the rolling period the auto-promotion budget covers.
	promotionWindow = 24 * time.Hour

	// defaultSweepInterval is how often the scheduler checks schedules and
	// drift signals.
	defaultSweepInterval = 5 * time.Minute
)

// Service orchestrates retraining: it evaluates triggers, submits a training
// job through the existing pipeline, evaluates the candidate, applies the
// acceptance gate plus the safety controls in docs/17, and promotes only what
// passes all of them.
//
// It owns no pipeline of its own. Every stage is the same code path a
// hand-driven training takes, which is what keeps an automatically promoted
// model indistinguishable from one a human shipped.
type Service struct {
	repo   Repository
	models ActiveModelSource
	caps   CapabilitySource
	fsets  FeatureSetSource
	train  TrainingSource
	exps   ExperimentSource
	evals  EvaluationSource
	reg    RegistrySource
	drift  DriftSource
	notify Notifier

	sweepInterval time.Duration
	pollInterval  time.Duration
	log           *slog.Logger

	// now is swappable in tests so cooldown maths does not need real sleeps.
	now func() time.Time
}

// NewService builds a Service. Collaborators are wired with the Set* methods;
// Trigger fails cleanly with 503-shaped errors when a required one is missing
// rather than panicking, matching the nil-safe wiring used elsewhere.
func NewService(repo Repository) *Service {
	return &Service{
		repo:          repo,
		sweepInterval: defaultSweepInterval,
		pollInterval:  pollInterval,
		log:           slog.Default(),
		now:           func() time.Time { return time.Now().UTC() },
	}
}

func (s *Service) SetActiveModelSource(m ActiveModelSource) { s.models = m }
func (s *Service) SetCapabilitySource(c CapabilitySource)   { s.caps = c }
func (s *Service) SetFeatureSetSource(f FeatureSetSource)   { s.fsets = f }
func (s *Service) SetTrainingSource(t TrainingSource)       { s.train = t }
func (s *Service) SetExperimentSource(e ExperimentSource)   { s.exps = e }
func (s *Service) SetEvaluationSource(e EvaluationSource)   { s.evals = e }
func (s *Service) SetRegistrySource(r RegistrySource)       { s.reg = r }
func (s *Service) SetDriftSource(d DriftSource)             { s.drift = d }
func (s *Service) SetNotifier(n Notifier)                   { s.notify = n }

// SetSweepInterval sets the scheduler tick; <= 0 disables the scheduler.
func (s *Service) SetSweepInterval(d time.Duration) { s.sweepInterval = d }

// SetPollInterval overrides the job poll cadence (tests use a short one).
func (s *Service) SetPollInterval(d time.Duration) {
	if d > 0 {
		s.pollInterval = d
	}
}

// SetLogger overrides the default logger.
func (s *Service) SetLogger(l *slog.Logger) {
	if l != nil {
		s.log = l
	}
}

// ErrRetrainingUnavailable is returned when the pipeline collaborators are not
// wired. The HTTP layer maps it to 503.
var ErrRetrainingUnavailable = domerr.New(domerr.CodeInternal, "retraining is not configured")

func (s *Service) ready() error {
	if s.repo == nil || s.models == nil || s.caps == nil || s.fsets == nil ||
		s.train == nil || s.exps == nil || s.evals == nil || s.reg == nil {
		return ErrRetrainingUnavailable
	}
	return nil
}

// ── policies ────────────────────────────────────────────────────────────────

// UpsertPolicy creates or replaces a capability's retraining policy.
func (s *Service) UpsertPolicy(ctx context.Context, in UpsertPolicyInput) (*Policy, error) {
	in.Normalize()
	if err := in.Validate(); err != nil {
		return nil, err
	}
	return s.repo.UpsertPolicy(ctx, in)
}

// GetPolicy returns a capability's policy.
func (s *Service) GetPolicy(ctx context.Context, capabilityID uuid.UUID) (*Policy, error) {
	return s.repo.GetPolicy(ctx, capabilityID)
}

// DeletePolicy disarms and soft-deletes a capability's policy.
func (s *Service) DeletePolicy(ctx context.Context, capabilityID uuid.UUID) error {
	return s.repo.DeletePolicy(ctx, capabilityID)
}

// ── triggering ──────────────────────────────────────────────────────────────

// TriggerInput is a request to start a retraining run.
type TriggerInput struct {
	CapabilityID uuid.UUID
	Trigger      Trigger
	CreatedBy    *uuid.UUID
	// Force skips the cooldown. Only a human may set it, and only on a manual
	// trigger — an automatic trigger that can wave away its own cooldown has no
	// cooldown at all.
	Force bool
}

// Trigger starts a retraining run after the safety controls allow it, and
// orchestrates the pipeline in the background. It returns as soon as the run is
// recorded, so an HTTP caller is not held open for the length of a training job.
func (s *Service) Trigger(ctx context.Context, in TriggerInput) (*Run, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if !in.Trigger.Valid() {
		return nil, domerr.New(domerr.CodeInvalidInput, "invalid trigger")
	}
	if in.Force && in.Trigger != TriggerManual {
		return nil, domerr.New(domerr.CodeInvalidInput, "only a manual trigger may force past the cooldown")
	}

	// The active model is the retraining subject; without one there is nothing
	// to reproduce, and nothing whose version to increment.
	active, err := s.models.ActiveModel(ctx, in.CapabilityID)
	if err != nil {
		return nil, err
	}

	policy, err := s.policyFor(ctx, in.CapabilityID)
	if err != nil {
		return nil, err
	}
	if policy != nil && !policy.Enabled && in.Trigger != TriggerManual {
		return nil, domerr.New(domerr.CodeConflict, "retraining policy is disabled for this capability")
	}

	// One run at a time. Two concurrent runs would race to register candidates
	// off the same feature set version and could both promote.
	if busy, err := s.repo.HasActiveRun(ctx, in.CapabilityID); err != nil {
		return nil, err
	} else if busy {
		return nil, domerr.New(domerr.CodeConflict, "a retraining run is already in progress for this capability")
	}

	if !in.Force {
		if err := s.checkCooldown(ctx, in.CapabilityID, policy); err != nil {
			return nil, err
		}
	}

	run := &Run{
		WorkspaceID:  active.WorkspaceID,
		CapabilityID: in.CapabilityID,
		Trigger:      in.Trigger,
		Status:       StatusPending,
		CreatedBy:    in.CreatedBy,
	}
	if policy != nil {
		run.PolicyID = &policy.ID
	}
	created, err := s.repo.CreateRun(ctx, run)
	if err != nil {
		return nil, err
	}
	if policy != nil {
		next := s.nextRunAt(policy)
		if err := s.repo.TouchPolicyRun(ctx, policy.ID, s.now(), next); err != nil {
			s.log.Warn("retraining: touch policy", "policy_id", policy.ID, "err", err)
		}
	}

	// The pipeline outlives the request: a training job takes minutes to hours.
	go func(runID uuid.UUID) {
		bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), trainingTimeout+evaluationTimeout)
		defer cancel()
		if err := s.Execute(bg, runID); err != nil {
			s.log.Error("retraining: run failed", "run_id", runID, "err", err)
		}
	}(created.ID)

	return created, nil
}

// policyFor loads the capability's policy, treating "no policy" as nil rather
// than an error: a manual retrain of a capability nobody configured is legal.
func (s *Service) policyFor(ctx context.Context, capabilityID uuid.UUID) (*Policy, error) {
	p, err := s.repo.GetPolicy(ctx, capabilityID)
	if err == nil {
		return p, nil
	}
	if de := domerr.As(err); de != nil && de.Code == domerr.CodeNotFound {
		return nil, nil
	}
	return nil, err
}

// checkCooldown enforces min_interval since the last run. A capability with no
// policy uses the default cooldown — an unconfigured capability is not an
// unprotected one.
func (s *Service) checkCooldown(ctx context.Context, capabilityID uuid.UUID, policy *Policy) error {
	cooldown := time.Duration(defaultMinIntervalSeconds) * time.Second
	if policy != nil {
		cooldown = policy.MinInterval()
	}
	last, err := s.repo.LastRunAt(ctx, capabilityID)
	if err != nil {
		return err
	}
	if last == nil {
		return nil
	}
	if elapsed := s.now().Sub(*last); elapsed < cooldown {
		return domerr.New(domerr.CodeConflict, fmt.Sprintf(
			"cooldown active: %s remaining of the %s minimum interval",
			(cooldown-elapsed).Truncate(time.Second), cooldown))
	}
	return nil
}

func (s *Service) nextRunAt(p *Policy) *time.Time {
	interval, ok := p.ScheduleInterval()
	if !p.ScheduleEnabled || !ok {
		return nil
	}
	t := s.now().Add(interval)
	return &t
}

// ── pipeline ────────────────────────────────────────────────────────────────

// Execute drives one run through train → register → evaluate → gate → promote.
// It is exported so a test (and a future queue worker) can run it synchronously.
func (s *Service) Execute(ctx context.Context, runID uuid.UUID) error {
	run, err := s.repo.GetRun(ctx, runID)
	if err != nil {
		return err
	}
	if run.Status.IsTerminal() {
		return nil
	}

	active, err := s.models.ActiveModel(ctx, run.CapabilityID)
	if err != nil {
		return s.fail(ctx, run, err)
	}
	cap, err := s.caps.Get(ctx, run.CapabilityID)
	if err != nil {
		return s.fail(ctx, run, err)
	}

	// Pin the newest version of the same feature set the active model used, so
	// a dataset refreshed since the last training is actually picked up.
	fsvID, err := s.fsets.LatestVersionOf(ctx, active.FeatureSetVersionID)
	if err != nil {
		return s.fail(ctx, run, err)
	}
	// Reproduce the active model's hyperparameters. Retraining changes the
	// data, not the configuration; silently falling back to defaults would make
	// the candidate incomparable to what it replaces.
	params, err := s.exps.Params(ctx, active.ExperimentID)
	if err != nil {
		return s.fail(ctx, run, err)
	}

	run.FeatureSetVersionID = &fsvID
	run.Status = StatusTraining
	if run, err = s.repo.UpdateRun(ctx, run); err != nil {
		return err
	}

	jobID, err := s.train.Submit(ctx, active.WorkspaceID, fsvID, active.Algorithm, params, run.CreatedBy)
	if err != nil {
		return s.fail(ctx, run, err)
	}
	run.TrainingJobID = &jobID
	if run, err = s.repo.UpdateRun(ctx, run); err != nil {
		return err
	}
	if err := s.await(ctx, trainingTimeout, func(c context.Context) (JobState, error) {
		return s.train.State(c, jobID)
	}); err != nil {
		return s.fail(ctx, run, fmt.Errorf("training: %w", err))
	}

	expID, artifactRef, err := s.exps.ByJob(ctx, jobID)
	if err != nil {
		return s.fail(ctx, run, err)
	}
	modelID, err := s.reg.RegisterCandidate(ctx, active.WorkspaceID, expID, fsvID,
		active.Name, active.Algorithm, artifactRef, run.CreatedBy)
	if err != nil {
		return s.fail(ctx, run, err)
	}
	run.ExperimentID = &expID
	run.ModelID = &modelID
	run.Status = StatusEvaluating
	if run, err = s.repo.UpdateRun(ctx, run); err != nil {
		return err
	}

	evalID, err := s.evals.Submit(ctx, active.WorkspaceID, modelID, run.CreatedBy)
	if err != nil {
		return s.fail(ctx, run, err)
	}
	run.EvaluationJobID = &evalID
	if run, err = s.repo.UpdateRun(ctx, run); err != nil {
		return err
	}
	if err := s.await(ctx, evaluationTimeout, func(c context.Context) (JobState, error) {
		return s.evals.State(c, evalID)
	}); err != nil {
		return s.fail(ctx, run, fmt.Errorf("evaluation: %w", err))
	}

	return s.gate(ctx, run, cap, active, modelID)
}

// gate applies the acceptance criteria, the comparison against the active
// model, and the promotion budget, in that order. Any failure rejects the
// candidate and leaves production untouched.
func (s *Service) gate(ctx context.Context, run *Run, cap *ai_capability.Capability, active ModelRef, modelID uuid.UUID) error {
	check, err := s.reg.AcceptanceCheck(ctx, modelID, run.CapabilityID)
	if err != nil {
		return s.fail(ctx, run, err)
	}
	run.AcceptanceCheck = check
	if !check.Passed {
		return s.reject(ctx, run, "acceptance criteria not met: "+check.FailureReason())
	}

	// docs/17: a retrained model must beat the version it replaces, not merely
	// clear an absolute threshold — otherwise quality erodes one passing
	// candidate at a time.
	if better, reason, err := s.beatsActive(ctx, cap, active.ID, modelID); err != nil {
		return s.fail(ctx, run, err)
	} else if !better {
		return s.reject(ctx, run, reason)
	}

	policy, err := s.policyFor(ctx, run.CapabilityID)
	if err != nil {
		return s.fail(ctx, run, err)
	}
	if policy == nil || policy.ApprovalMode != ApprovalAutomatic {
		run.Status = StatusAwaitingApproval
		run.Reason = "candidate passed the gate; awaiting owner approval"
		return s.finish(ctx, run)
	}

	// Budget is checked last: a candidate that would have been rejected anyway
	// must not consume it.
	used, err := s.repo.CountAutoPromotionsSince(ctx, run.CapabilityID, s.now().Add(-promotionWindow))
	if err != nil {
		return s.fail(ctx, run, err)
	}
	if used >= policy.MaxAutoPromotions {
		run.Status = StatusAwaitingApproval
		return s.finishWithReason(ctx, run, fmt.Sprintf(
			"candidate passed the gate but the automatic promotion budget is spent (%d in the last %s); awaiting owner approval",
			used, promotionWindow))
	}

	if err := s.reg.Promote(ctx, modelID, run.CapabilityID, run.CreatedBy); err != nil {
		return s.fail(ctx, run, err)
	}
	run.Status = StatusPromoted
	run.Reason = "candidate passed the gate and was promoted automatically"
	return s.finish(ctx, run)
}

// beatsActive compares the candidate against the active model on the primary
// acceptance metric — the first rule's metric, whose operator also tells us
// which direction is better.
//
// With no acceptance criteria there is no defined notion of "better", so the
// comparison is skipped rather than invented. The same is true when the active
// model has never been evaluated: the first retrain of a model that predates
// evaluation must not be blocked by a comparison it cannot make.
func (s *Service) beatsActive(ctx context.Context, cap *ai_capability.Capability, activeID, candidateID uuid.UUID) (bool, string, error) {
	if cap.AcceptanceCriteria.IsEmpty() {
		return true, "", nil
	}
	rule := cap.AcceptanceCriteria.Rules[0]
	higherIsBetter, comparable := directionOf(rule.Operator)
	if !comparable {
		return true, "", nil
	}

	candidateMetrics, err := s.evals.Metrics(ctx, candidateID)
	if err != nil {
		return false, "", err
	}
	candidate, ok := ai_capability.NumericMetric(candidateMetrics, rule.Metric)
	if !ok {
		return false, fmt.Sprintf("candidate report has no %q metric to compare", rule.Metric), nil
	}

	activeMetrics, err := s.evals.Metrics(ctx, activeID)
	if err != nil {
		if de := domerr.As(err); de != nil && de.Code == domerr.CodeNotFound {
			return true, "", nil // active model was never evaluated
		}
		return false, "", err
	}
	current, ok := ai_capability.NumericMetric(activeMetrics, rule.Metric)
	if !ok {
		return true, "", nil
	}

	if higherIsBetter && candidate < current {
		return false, fmt.Sprintf("candidate %s %.6g is worse than the active model's %.6g",
			rule.Metric, candidate, current), nil
	}
	if !higherIsBetter && candidate > current {
		return false, fmt.Sprintf("candidate %s %.6g is worse than the active model's %.6g",
			rule.Metric, candidate, current), nil
	}
	return true, "", nil
}

// directionOf reports whether a higher metric value is better for an operator,
// and whether the operator implies a direction at all (`==` does not).
func directionOf(op ai_capability.AcceptanceOperator) (higherIsBetter, comparable bool) {
	switch op {
	case ai_capability.OpGTE, ai_capability.OpGT:
		return true, true
	case ai_capability.OpLTE, ai_capability.OpLT:
		return false, true
	default:
		return false, false
	}
}

// await polls a job until it finishes, the deadline passes, or ctx is done.
func (s *Service) await(ctx context.Context, timeout time.Duration, state func(context.Context) (JobState, error)) error {
	deadline := s.now().Add(timeout)
	t := time.NewTicker(s.pollInterval)
	defer t.Stop()
	for {
		st, err := state(ctx)
		if err != nil {
			return err
		}
		if st.Done {
			if st.Succeeded {
				return nil
			}
			if st.Error == "" {
				st.Error = "job did not succeed"
			}
			return fmt.Errorf("%s", st.Error)
		}
		if s.now().After(deadline) {
			return fmt.Errorf("timed out after %s", timeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
}

// ── approval & terminal states ──────────────────────────────────────────────

// Approve promotes a candidate that passed the gate and was parked for a human.
// It re-runs the acceptance check rather than trusting the stored one: the
// evaluation report or the criteria may have changed while the run waited.
func (s *Service) Approve(ctx context.Context, runID uuid.UUID, approvedBy *uuid.UUID) (*Run, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	run, err := s.repo.GetRun(ctx, runID)
	if err != nil {
		return nil, err
	}
	if run.Status != StatusAwaitingApproval {
		return nil, domerr.New(domerr.CodeConflict,
			"only a run awaiting approval can be approved (current status: "+string(run.Status)+")")
	}
	if run.ModelID == nil {
		return nil, domerr.New(domerr.CodeConflict, "run has no candidate model")
	}

	check, err := s.reg.AcceptanceCheck(ctx, *run.ModelID, run.CapabilityID)
	if err != nil {
		return nil, err
	}
	run.AcceptanceCheck = check
	if !check.Passed {
		if _, rerr := s.repo.UpdateRun(ctx, withReject(run, "acceptance criteria no longer met: "+check.FailureReason())); rerr != nil {
			return nil, rerr
		}
		return nil, domerr.New(domerr.CodeInvalidInput, "approval blocked: "+check.FailureReason())
	}

	run.ApprovedBy = approvedBy
	if err := s.reg.Promote(ctx, *run.ModelID, run.CapabilityID, approvedBy); err != nil {
		return nil, err
	}
	run.Status = StatusPromoted
	run.Reason = "candidate approved and promoted by an owner"
	out, err := s.repo.UpdateRun(ctx, run)
	if err != nil {
		return nil, err
	}
	s.notifyFinished(ctx, out)
	return out, nil
}

// Reject discards a candidate awaiting approval.
func (s *Service) Reject(ctx context.Context, runID uuid.UUID, reason string, by *uuid.UUID) (*Run, error) {
	run, err := s.repo.GetRun(ctx, runID)
	if err != nil {
		return nil, err
	}
	if run.Status != StatusAwaitingApproval {
		return nil, domerr.New(domerr.CodeConflict,
			"only a run awaiting approval can be rejected (current status: "+string(run.Status)+")")
	}
	if reason == "" {
		reason = "rejected by an owner"
	}
	run.ApprovedBy = by
	out, err := s.repo.UpdateRun(ctx, withReject(run, reason))
	if err != nil {
		return nil, err
	}
	s.notifyFinished(ctx, out)
	return out, nil
}

// Get returns a run.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Run, error) { return s.repo.GetRun(ctx, id) }

// ListRuns returns a page of a capability's retraining history.
func (s *Service) ListRuns(ctx context.Context, p RunListParams) ([]*Run, int, error) {
	return s.repo.ListRuns(ctx, p)
}

func withReject(run *Run, reason string) *Run {
	run.Status = StatusRejected
	run.Reason = reason
	return run
}

// reject records a candidate that lost the gate. The active version is
// untouched, and the run is kept as evidence (docs/17 "Retain Failed Runs").
func (s *Service) reject(ctx context.Context, run *Run, reason string) error {
	_, err := s.repo.UpdateRun(ctx, withReject(run, reason))
	if err != nil {
		return err
	}
	s.log.Info("retraining: candidate rejected", "run_id", run.ID, "reason", reason)
	s.notifyFinished(ctx, run)
	return nil
}

// fail records a pipeline error. The error is returned to the caller; a failure
// to persist it is returned instead, since then nothing recorded what happened.
func (s *Service) fail(ctx context.Context, run *Run, cause error) error {
	run.Status = StatusFailed
	run.Error = cause.Error()
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if _, err := s.repo.UpdateRun(writeCtx, run); err != nil {
		s.log.Error("retraining: record failed run", "run_id", run.ID, "err", err)
		return err
	}
	s.notifyFinished(writeCtx, run)
	return cause
}

func (s *Service) finish(ctx context.Context, run *Run) error {
	out, err := s.repo.UpdateRun(ctx, run)
	if err != nil {
		return err
	}
	s.notifyFinished(ctx, out)
	return nil
}

func (s *Service) finishWithReason(ctx context.Context, run *Run, reason string) error {
	run.Reason = reason
	return s.finish(ctx, run)
}

func (s *Service) notifyFinished(ctx context.Context, run *Run) {
	if s.notify != nil {
		s.notify.RetrainingFinished(ctx, run)
	}
}

// ── scheduler ───────────────────────────────────────────────────────────────

// StartScheduler runs the schedule and drift sweeps on a ticker until the
// returned stop function is called. It is a no-op when the interval is unset or
// the service is not fully wired, so a control plane without a training runtime
// still boots.
func (s *Service) StartScheduler() func() {
	if s.sweepInterval <= 0 || s.ready() != nil {
		s.log.Info("retraining: scheduler disabled", "interval", s.sweepInterval)
		return func() {}
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		t := time.NewTicker(s.sweepInterval)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				s.Sweep(context.Background())
			}
		}
	}()
	s.log.Info("retraining: scheduler started", "interval", s.sweepInterval)
	return func() {
		close(stop)
		<-done
	}
}

// Sweep fires due schedules and drift triggers once. Exported so a test can
// drive it without a ticker.
func (s *Service) Sweep(ctx context.Context) {
	s.sweepSchedules(ctx)
	s.sweepDrift(ctx)
}

func (s *Service) sweepSchedules(ctx context.Context) {
	policies, err := s.repo.ListDuePolicies(ctx, s.now())
	if err != nil {
		s.log.Error("retraining: list due policies", "err", err)
		return
	}
	for _, p := range policies {
		s.fire(ctx, p.CapabilityID, TriggerSchedule)
	}
}

// sweepDrift fires a retraining run for every armed capability whose latest
// drift score exceeds its threshold. The drift signal is read, never computed,
// here: P-082 owns the scoring, and a capability whose drift was never
// evaluated is skipped rather than assumed healthy.
func (s *Service) sweepDrift(ctx context.Context) {
	if s.drift == nil {
		return
	}
	policies, err := s.repo.ListDriftPolicies(ctx)
	if err != nil {
		s.log.Error("retraining: list drift policies", "err", err)
		return
	}
	for _, p := range policies {
		score, at, ok, err := s.drift.LatestDatasetDriftScore(ctx, p.CapabilityID)
		if err != nil {
			s.log.Error("retraining: read drift score", "capability_id", p.CapabilityID, "err", err)
			continue
		}
		if !ok || score <= p.DriftThreshold {
			continue
		}
		// A drift score older than the cooldown is stale evidence: it very
		// likely already fired the run that is now inside its cooldown.
		if p.LastRunAt != nil && !at.After(*p.LastRunAt) {
			continue
		}
		s.log.Info("retraining: drift trigger fired",
			"capability_id", p.CapabilityID, "score", score, "threshold", p.DriftThreshold)
		s.fire(ctx, p.CapabilityID, TriggerDrift)
	}
}

// fire triggers a run, logging the expected refusals (cooldown, run in flight)
// at debug rather than error: a sweep that runs every 5 minutes will hit them
// constantly, and they are the safety controls working.
func (s *Service) fire(ctx context.Context, capabilityID uuid.UUID, trigger Trigger) {
	_, err := s.Trigger(ctx, TriggerInput{CapabilityID: capabilityID, Trigger: trigger})
	if err == nil {
		return
	}
	if de := domerr.As(err); de != nil && de.Code == domerr.CodeConflict {
		s.log.Debug("retraining: trigger skipped", "capability_id", capabilityID,
			"trigger", trigger, "reason", err)
		return
	}
	s.log.Error("retraining: trigger failed", "capability_id", capabilityID,
		"trigger", trigger, "err", err)
}
