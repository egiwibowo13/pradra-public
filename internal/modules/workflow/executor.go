package workflow

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Execute drives one run through its DAG until it reaches a terminal step, an
// error, or an approval that parks it. It is resumable: it rebuilds the run
// context from the persisted step runs, so a run resumed after an approval
// continues exactly where it paused. Exported so a worker, a test, or Approve
// can drive it.
func (s *Service) Execute(ctx context.Context, runID uuid.UUID) error {
	run, err := s.repo.GetRun(ctx, runID)
	if err != nil {
		return err
	}
	if run.Status.IsTerminal() {
		return nil
	}
	def := run.Snapshot.Definition

	// Rebuild the context from step runs that already succeeded (a resume after
	// approval, or a re-delivery). outputs[stepKey] = that step's output.
	outputs := map[string]map[string]any{}
	byKey := map[string]*StepRun{}
	for _, sr := range run.Steps {
		byKey[sr.StepKey] = sr
		if sr.Status == StepSucceeded {
			outputs[sr.StepKey] = sr.Output
		}
	}
	rc := runContext{trigger: run.Input, outputs: outputs}

	if run.Status == RunQueued {
		run.Status = RunRunning
		if run, err = s.repo.UpdateRun(ctx, run); err != nil {
			return err
		}
	}

	cur := run.CurrentStepKey
	if cur == "" {
		cur = def.Start
	}
	// Guard against a runaway walk (a definition that slipped past cycle
	// detection); bounded by the number of steps.
	for i := 0; i <= len(def.Steps); i++ {
		if cur == "" {
			return s.succeed(ctx, run, rc)
		}
		step, ok := def.step(cur)
		if !ok {
			return s.failRun(ctx, run, fmt.Sprintf("step %q not found in definition", cur))
		}

		// Resume: a step that already succeeded advances without re-running.
		if existing := byKey[cur]; existing != nil && existing.Status == StepSucceeded {
			cur = s.nextStep(step, existing.Output)
			continue
		}

		outcome := s.runStep(ctx, run, step, &rc)
		switch outcome.status {
		case StepSucceeded, StepSkipped:
			rc.outputs[step.Key] = outcome.output
			cur = s.nextStep(step, outcome.output)
		case StepAwaitingApproval:
			return s.park(ctx, run, step)
		default: // failed
			return s.failRun(ctx, run, outcome.err)
		}
	}
	return s.failRun(ctx, run, "workflow exceeded its step budget (possible cycle)")
}

// runContext is the data a step's references resolve against: the trigger
// payload and every prior step's output.
type runContext struct {
	trigger map[string]any
	outputs map[string]map[string]any
}

// stepOutcome is the result of executing one step.
type stepOutcome struct {
	status StepStatus
	output map[string]any
	err    string
}

// nextStep picks the successor step key. A condition branches on its boolean
// result; every other step follows its single Next.
func (s *Service) nextStep(step Step, output map[string]any) string {
	if step.Type == StepCondition {
		if truthy(output["result"]) {
			return step.OnTrue
		}
		return step.OnFalse
	}
	return step.Next
}

// runStep executes one step according to its type and records the step run.
func (s *Service) runStep(ctx context.Context, run *Run, step Step, rc *runContext) stepOutcome {
	prior := s.priorStep(run, step.Key)
	attempt := 0
	if prior != nil {
		attempt = prior.Attempt
	}
	idemKey := fmt.Sprintf("%s:%s", run.ID, step.Key)

	switch step.Type {
	case StepCapability:
		return s.runCapability(ctx, run, step, rc, idemKey)
	case StepExternalAction:
		return s.runExternal(ctx, run, step, rc, idemKey, attempt)
	case StepTransform:
		out := s.resolveMapping(step.Mapping, rc)
		return s.persistStep(ctx, run, step, out, StepSucceeded, "", idemKey, 1, nil)
	case StepCondition:
		result, err := s.evalCondition(step.Condition, rc)
		if err != nil {
			return s.persistStep(ctx, run, step, nil, StepFailed, err.Error(), idemKey, 1, nil)
		}
		return s.persistStep(ctx, run, step, map[string]any{"result": result}, StepSucceeded, "", idemKey, 1, nil)
	case StepApproval:
		return s.runApproval(ctx, run, step, rc, idemKey)
	default:
		return s.persistStep(ctx, run, step, nil, StepFailed, "unknown step type", idemKey, 1, nil)
	}
}

func (s *Service) priorStep(run *Run, key string) *StepRun {
	for _, sr := range run.Steps {
		if sr.StepKey == key {
			return sr
		}
	}
	return nil
}

// runCapability scores a capability step, enforcing the deployment snapshot and
// retrying a retryable failure (MODEL_UNAVAILABLE / timeout).
func (s *Service) runCapability(ctx context.Context, run *Run, step Step, rc *runContext, idemKey string) stepOutcome {
	if s.predictor == nil {
		return s.persistStep(ctx, run, step, nil, StepFailed, "prediction runtime is not configured", idemKey, 1, nil)
	}
	if step.CapabilityID == nil {
		return s.persistStep(ctx, run, step, nil, StepFailed, "capability step has no capability_id", idemKey, 1, nil)
	}
	// Snapshot enforcement: the run pinned this capability's deployment at start.
	// If it changed since, fail rather than silently score a different model.
	if err := s.checkSnapshot(ctx, run, *step.CapabilityID); err != nil {
		return s.persistStep(ctx, run, step, nil, StepFailed, err.Error(), idemKey, 1, nil)
	}
	input := s.resolveMapping(step.Inputs, rc)

	var lastErr string
	for attempt := 1; attempt <= maxCapabilityAttempts; attempt++ {
		out, retryable, err := s.predictor.Predict(ctx, *step.CapabilityID, input)
		if err == nil {
			return s.persistStep(ctx, run, step, out, StepSucceeded, "", idemKey, attempt, input)
		}
		lastErr = err.Error()
		if !retryable || attempt == maxCapabilityAttempts {
			break
		}
		if !s.backoff(ctx) {
			lastErr = ctx.Err().Error()
			break
		}
	}
	return s.persistStep(ctx, run, step, nil, StepFailed, lastErr, idemKey, maxCapabilityAttempts, input)
}

// runExternal performs an external action through a connector. It retries only
// when the step is declared idempotent and the connector reports the failure
// retryable — a non-idempotent action must never run twice, so a retry that
// might double-create is not attempted at all.
func (s *Service) runExternal(ctx context.Context, run *Run, step Step, rc *runContext, idemKey string, startAttempt int) stepOutcome {
	if s.external == nil {
		return s.persistStep(ctx, run, step, nil, StepFailed, "external actions are not configured", idemKey, 1, nil)
	}
	if step.ConnectorID == nil {
		return s.persistStep(ctx, run, step, nil, StepFailed, "external action step has no connector_id", idemKey, 1, nil)
	}
	input := s.resolveMapping(step.Inputs, rc)

	max := 1
	if step.Idempotent {
		max = maxExternalAttempts
	}
	var lastErr string
	for attempt := 1; attempt <= max; attempt++ {
		out, retryable, err := s.external.Execute(ctx, *step.ConnectorID, input, idemKey)
		if err == nil {
			return s.persistStep(ctx, run, step, out, StepSucceeded, "", idemKey, attempt, input)
		}
		lastErr = err.Error()
		if !step.Idempotent || !retryable || attempt == max {
			break
		}
		if !s.backoff(ctx) {
			lastErr = ctx.Err().Error()
			break
		}
	}
	return s.persistStep(ctx, run, step, nil, StepFailed, lastErr, idemKey, max, input)
}

// runApproval parks the run for a human, unless a guard says approval is not
// required. When a guard is present and false, the step is skipped and the run
// proceeds — approval is only demanded when the guard condition holds.
func (s *Service) runApproval(ctx context.Context, run *Run, step Step, rc *runContext, idemKey string) stepOutcome {
	if step.Guard != nil {
		hold, err := s.evalCondition(step.Guard, rc)
		if err != nil {
			return s.persistStep(ctx, run, step, nil, StepFailed, "approval guard: "+err.Error(), idemKey, 1, nil)
		}
		if !hold {
			return s.persistStep(ctx, run, step, map[string]any{"approved": false, "skipped": true}, StepSkipped, "", idemKey, 1, nil)
		}
	}
	expires := s.now().Add(time.Duration(step.TTLSeconds) * time.Second)
	sr := &StepRun{
		RunID:          run.ID,
		StepKey:        step.Key,
		StepType:       step.Type,
		Status:         StepAwaitingApproval,
		Attempt:        1,
		IdempotencyKey: idemKey,
		ExpiresAt:      &expires,
	}
	if _, err := s.repo.UpsertStepRun(ctx, sr); err != nil {
		return stepOutcome{status: StepFailed, err: err.Error()}
	}
	return stepOutcome{status: StepAwaitingApproval}
}

// checkSnapshot verifies the capability's active deployment still matches the
// one frozen at run start.
func (s *Service) checkSnapshot(ctx context.Context, run *Run, capabilityID uuid.UUID) error {
	if s.deploys == nil {
		return nil
	}
	snap, ok := run.Snapshot.Deployments[capabilityID.String()]
	if !ok {
		return nil // nothing was snapshotted (resolver added later); do not block
	}
	cur, ok, err := s.deploys.ActiveDeployment(ctx, capabilityID)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("capability %s is no longer deployed", capabilityID)
	}
	if cur.DeploymentID != snap.DeploymentID {
		return fmt.Errorf("capability %s deployment changed since the run started; refusing to score a different model version", capabilityID)
	}
	return nil
}

// persistStep records a step run and returns the outcome to the executor.
func (s *Service) persistStep(ctx context.Context, run *Run, step Step, output map[string]any, status StepStatus, errMsg, idemKey string, attempt int, input map[string]any) stepOutcome {
	sr := &StepRun{
		RunID:          run.ID,
		StepKey:        step.Key,
		StepType:       step.Type,
		Status:         status,
		Input:          input,
		Output:         output,
		Attempt:        attempt,
		IdempotencyKey: idemKey,
		Error:          errMsg,
	}
	if _, err := s.repo.UpsertStepRun(ctx, sr); err != nil {
		return stepOutcome{status: StepFailed, err: err.Error()}
	}
	return stepOutcome{status: status, output: output, err: errMsg}
}

func (s *Service) backoff(ctx context.Context) bool {
	if s.retryBackoff <= 0 {
		return true
	}
	t := time.NewTimer(s.retryBackoff)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// ── terminal states ──────────────────────────────────────────────────────────

func (s *Service) succeed(ctx context.Context, run *Run, rc runContext) error {
	run.Status = RunSucceeded
	run.CurrentStepKey = ""
	run.Outputs = flatten(rc.outputs)
	return s.finish(ctx, run)
}

func (s *Service) failRun(ctx context.Context, run *Run, msg string) error {
	run.Status = RunFailed
	run.Error = msg
	if err := s.finish(ctx, run); err != nil {
		return err
	}
	return fmt.Errorf("%s", msg)
}

// park records that the run is waiting on an approval step and stops the walk.
func (s *Service) park(ctx context.Context, run *Run, step Step) error {
	run.Status = RunAwaitingApproval
	run.CurrentStepKey = step.Key
	_, err := s.repo.UpdateRun(ctx, run)
	if err != nil {
		return err
	}
	s.log.Info("workflow: run parked for approval", "run_id", run.ID, "step", step.Key)
	return nil
}

func (s *Service) finish(ctx context.Context, run *Run) error {
	out, err := s.repo.UpdateRun(ctx, run)
	if err != nil {
		return err
	}
	if s.notify != nil {
		s.notify.WorkflowRunFinished(ctx, out)
	}
	return nil
}

// flatten collapses per-step outputs into one map keyed "<step>.<field>", a
// caller-friendly view of everything the run produced.
func flatten(outputs map[string]map[string]any) map[string]any {
	out := map[string]any{}
	for step, fields := range outputs {
		for k, v := range fields {
			out[step+"."+k] = v
		}
	}
	return out
}

// ── approval ─────────────────────────────────────────────────────────────────

// Approve resolves a parked approval step and resumes the run. Following the
// retraining precedent, it re-evaluates the step's guard at approval time rather
// than trusting the evaluation made when the run parked: the context may have
// changed while it waited.
func (s *Service) Approve(ctx context.Context, stepRunID uuid.UUID, approvedBy *uuid.UUID) (*StepRun, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	sr, err := s.repo.GetStepRun(ctx, stepRunID)
	if err != nil {
		return nil, err
	}
	if sr.Status != StepAwaitingApproval {
		return nil, domerr.New(domerr.CodeConflict, "only a step awaiting approval can be approved (current: "+string(sr.Status)+")")
	}
	run, err := s.repo.GetRun(ctx, sr.RunID)
	if err != nil {
		return nil, err
	}
	step, ok := run.Snapshot.Definition.step(sr.StepKey)
	if !ok {
		return nil, domerr.New(domerr.CodeConflict, "step no longer exists in the run's definition")
	}
	if step.Guard != nil {
		rc := s.rebuildContext(run)
		hold, gerr := s.evalCondition(step.Guard, &rc)
		if gerr != nil {
			return nil, domerr.New(domerr.CodeInvalidInput, "approval guard could not be evaluated: "+gerr.Error())
		}
		if !hold {
			return nil, domerr.New(domerr.CodeConflict, "approval blocked: the guard condition no longer holds")
		}
	}

	sr.Status = StepSucceeded
	sr.ApprovedBy = approvedBy
	sr.Output = map[string]any{"approved": true}
	updated, err := s.repo.UpsertStepRun(ctx, sr)
	if err != nil {
		return nil, err
	}
	// Resume the walk from the approved step. Run inline: the caller is an owner
	// pressing a button, and the remaining work is short.
	go func() {
		bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), runTimeout)
		defer cancel()
		if err := s.Execute(bg, run.ID); err != nil {
			s.log.Error("workflow: resume after approval failed", "run_id", run.ID, "err", err)
		}
	}()
	return updated, nil
}

// Reject discards a parked approval and fails the run.
func (s *Service) Reject(ctx context.Context, stepRunID uuid.UUID, reason string, by *uuid.UUID) (*StepRun, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	sr, err := s.repo.GetStepRun(ctx, stepRunID)
	if err != nil {
		return nil, err
	}
	if sr.Status != StepAwaitingApproval {
		return nil, domerr.New(domerr.CodeConflict, "only a step awaiting approval can be rejected (current: "+string(sr.Status)+")")
	}
	if reason == "" {
		reason = "rejected by an owner"
	}
	sr.Status = StepFailed
	sr.ApprovedBy = by
	sr.Error = reason
	updated, err := s.repo.UpsertStepRun(ctx, sr)
	if err != nil {
		return nil, err
	}
	run, err := s.repo.GetRun(ctx, sr.RunID)
	if err != nil {
		return nil, err
	}
	run.Status = RunFailed
	run.Error = "approval rejected: " + reason
	if err := s.finish(ctx, run); err != nil {
		return nil, err
	}
	return updated, nil
}

// rebuildContext reconstructs the run context from succeeded step runs, for a
// guard re-evaluation at approval time.
func (s *Service) rebuildContext(run *Run) runContext {
	outputs := map[string]map[string]any{}
	for _, sr := range run.Steps {
		if sr.Status == StepSucceeded {
			outputs[sr.StepKey] = sr.Output
		}
	}
	return runContext{trigger: run.Input, outputs: outputs}
}

// ── scheduler ────────────────────────────────────────────────────────────────

// StartScheduler runs the schedule + approval-expiry sweeps on a ticker until
// the returned stop function is called. A no-op when the interval is unset or
// the service is not wired.
func (s *Service) StartScheduler() func() {
	if s.sweepInterval <= 0 || s.ready() != nil {
		s.log.Info("workflow: scheduler disabled", "interval", s.sweepInterval)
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
	s.log.Info("workflow: scheduler started", "interval", s.sweepInterval)
	return func() {
		close(stop)
		<-done
	}
}

// Sweep fires due schedules and expires overdue approvals once. Exported so a
// test can drive it without a ticker.
func (s *Service) Sweep(ctx context.Context) {
	s.sweepSchedules(ctx)
	s.expireApprovals(ctx)
}

func (s *Service) sweepSchedules(ctx context.Context) {
	due, err := s.repo.ListDue(ctx, s.now())
	if err != nil {
		s.log.Error("workflow: list due", "err", err)
		return
	}
	for _, w := range due {
		if _, err := s.Trigger(ctx, TriggerInput{WorkflowID: w.ID, Trigger: RunTriggerSchedule}); err != nil {
			if de := domerr.As(err); de != nil && de.Code == domerr.CodeConflict {
				s.log.Debug("workflow: scheduled trigger skipped", "workflow_id", w.ID, "reason", err)
				continue
			}
			s.log.Error("workflow: scheduled trigger failed", "workflow_id", w.ID, "err", err)
		}
	}
}

// expireApprovals moves parked approvals past their TTL to expired, and fails
// their runs — a parked approval must never hold state forever.
func (s *Service) expireApprovals(ctx context.Context) {
	expired, err := s.repo.ListExpiredApprovals(ctx, s.now())
	if err != nil {
		s.log.Error("workflow: list expired approvals", "err", err)
		return
	}
	for _, sr := range expired {
		sr.Status = StepExpired
		sr.Error = "approval TTL expired"
		if _, err := s.repo.UpsertStepRun(ctx, sr); err != nil {
			s.log.Error("workflow: expire step", "step_run_id", sr.ID, "err", err)
			continue
		}
		run, err := s.repo.GetRun(ctx, sr.RunID)
		if err != nil {
			s.log.Error("workflow: get run for expiry", "run_id", sr.RunID, "err", err)
			continue
		}
		if run.Status.IsTerminal() {
			continue
		}
		run.Status = RunExpired
		run.Error = fmt.Sprintf("approval step %q expired", sr.StepKey)
		if err := s.finish(ctx, run); err != nil {
			s.log.Error("workflow: finish expired run", "run_id", run.ID, "err", err)
		}
	}
}

// ── events ───────────────────────────────────────────────────────────────────

// EventOccurred starts a run of every active workflow in a workspace whose
// current version subscribes to the given platform event (e.g. a batch
// prediction finishing, a drift run succeeding). Cross-workspace fan-out is not
// possible: a workflow only ever references its own workspace.
func (s *Service) EventOccurred(ctx context.Context, workspaceID uuid.UUID, event string, payload map[string]any) {
	if s.ready() != nil || event == "" {
		return
	}
	active, err := s.repo.ListActive(ctx)
	if err != nil {
		s.log.Error("workflow: list active for event", "err", err)
		return
	}
	for _, w := range active {
		if w.WorkspaceID != workspaceID || w.CurrentVersion == nil {
			continue
		}
		if !subscribes(w.CurrentVersion.Definition, event) {
			continue
		}
		if _, err := s.Trigger(ctx, TriggerInput{
			WorkflowID: w.ID, Trigger: RunTriggerEvent, Input: payload,
		}); err != nil {
			s.log.Error("workflow: event trigger failed", "workflow_id", w.ID, "event", event, "err", err)
		}
	}
}

func subscribes(def Definition, event string) bool {
	for _, e := range def.eventTriggers() {
		if e == event {
			return true
		}
	}
	return false
}
