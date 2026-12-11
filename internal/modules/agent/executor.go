package agent

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/agenttool"
	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	"github.com/aiforge/aiforge/internal/modules/modeladapter"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Execute drives one run through the plan → tool → observe loop until it
// finalizes a contract-valid output, a guardrail stops it, or a consequential
// call parks it for approval. It is resumable: the loop context is rebuilt
// from the persisted trace, so a run resumed after an approval continues
// exactly where it paused.
//
// Every step is persisted BEFORE the loop proceeds — the trace is run state,
// not telemetry, so "no trace, no run" holds by construction: a trace write
// failure aborts the run.
func (s *Service) Execute(ctx context.Context, runID uuid.UUID) error {
	return s.execute(ctx, runID, nil)
}

// execute is Execute with an optional progress emitter (P-205). The emitter only
// OBSERVES: every emit is best-effort and nil-safe, so the loop's logic, its
// guardrail order and its trace are identical whether or not anyone is watching.
// A streamed run and a background run are the same run.
func (s *Service) execute(ctx context.Context, runID uuid.UUID, em *emitter) error {
	if err := s.ready(); err != nil {
		return err
	}
	run, err := s.repo.GetRun(ctx, runID)
	if err != nil {
		return err
	}
	if run.Status.IsTerminal() {
		return nil
	}
	cfg, err := s.configOrDefault(ctx, run.CapabilityID)
	if err != nil {
		return s.failRun(ctx, run, "load agent config: "+err.Error())
	}
	cap, err := s.caps.Get(ctx, run.CapabilityID)
	if err != nil {
		return s.failRun(ctx, run, "load capability: "+err.Error())
	}
	adapter, modelID, err := s.models.ResolveForCapability(ctx, run.CapabilityID, 0)
	if err != nil {
		return s.failRun(ctx, run, "resolve pinned model: "+err.Error())
	}
	granted, err := s.tools.GrantedTools(ctx, run.CapabilityID)
	if err != nil {
		return s.failRun(ctx, run, "load tool grants: "+err.Error())
	}
	price := s.priceFor(ctx, run.CapabilityID)

	// App-context grounding (P-206). What the user was looking at is prefetched
	// through the same Dispatch a model-proposed call goes through, and its
	// digest rides at the very END of the user prompt — never in the system
	// prompt, which must stay byte-identical between turns to keep qualifying
	// for provider-side prompt caching.
	//
	// It is resolved here, once per execution, rather than per turn: the record
	// on screen does not change mid-run, and re-reading it every turn would spend
	// a tool call per iteration to produce the same block.
	var grounding agenttool.Grounding
	if run.AppContext != nil {
		grounding = s.tools.Ground(ctx, agenttool.GroundRequest{
			CapabilityID:         run.CapabilityID,
			OrgID:                run.OrgID,
			WorkspaceID:          run.WorkspaceID,
			Context:              *run.AppContext,
			Invoker:              run.CreatedBy,
			Principal:            run.Principal,
			RunID:                &run.ID,
			AllowReversibleWrite: cfg.AllowReversibleWrite,
			DryRun:               run.EvalMode,
		})
	}

	// Conversation replay (P-204), only for a session-bound run. A failure here
	// fails the run rather than looping without memory: an agent that silently
	// forgot the conversation looks like a bad agent, and the caller cannot tell.
	history := ""
	if run.SessionID != nil && s.convo != nil {
		h, herr := s.convo.SessionContext(ctx, *run.SessionID, run.CapabilityID)
		if herr != nil {
			return s.failRun(ctx, run, "load conversation context: "+herr.Error())
		}
		history = h
	}

	// Tool selection budget (P-206). The manifest is paid for on every turn, so
	// the model is offered a budgeted subset rather than the whole allowlist.
	//
	// Selected ONCE per run, not per turn, for two reasons: the inputs (the goal,
	// the conversation, the screen) do not change within a run, so a per-turn
	// pass would produce the same answer at extra cost; and a catalogue that
	// changed mid-run would make the model's earlier plan reference a tool that
	// has since disappeared. It also keeps the system prompt byte-identical
	// between turns.
	tools := s.selectTools(run, cfg, granted, history, grounding)

	// The wall clock runs from the FIRST start — a resume after a day-long
	// approval park gets a fresh window for the remaining work, but a single
	// uninterrupted run is bounded hard.
	now := s.now()
	if run.StartedAt == nil {
		run.StartedAt = &now
	}
	wallDeadline := now.Add(time.Duration(cfg.MaxWallTimeSeconds) * time.Second)
	loopCtx, cancel := context.WithDeadline(ctx, wallDeadline)
	defer cancel()

	run.Status = RunRunning
	run.ModelIdentifier = modelID
	if run, err = s.repo.UpdateRun(ctx, run); err != nil {
		return err
	}
	steps := run.Steps
	nextSeq := maxSeq(steps) + 1

	system := buildSystemPrompt(cfg, tools, cap)

	for {
		// ── guardrails, in a fixed order, checked before every model call ──
		if stop := s.guardrails(ctx, loopCtx, run, cfg); stop != "" {
			return s.failRun(ctx, run, stop)
		}

		// ── one model turn ──
		em.state(PhaseGenerating)
		spanCtx, end := s.span(loopCtx, "agent.turn", map[string]string{
			"run_id": run.ID.String(), "capability_id": run.CapabilityID.String(),
		})
		res, gerr := adapter.Generate(spanCtx, modeladapter.GenerateRequest{
			// Only the goal and the trace reach the model. run.Principal is NOT
			// passed here and must never be: the caller's end-user identity is
			// a scoping input for tool handlers (P-200 D6), and a model that
			// could read it could also be talked into forging it.
			ModelIdentifier: modelID, System: system,
			Prompt: buildUserPrompt(history, run.Goal, steps, grounding.Block),
		})
		end()
		if gerr != nil {
			if loopCtx.Err() != nil {
				return s.failRun(ctx, run, wallTimeMsg(cfg))
			}
			return s.failRun(ctx, run, "model call failed: "+gerr.Error())
		}
		run.Turns++
		turnCost := price.Cost(res.Usage.InputTokens, res.Usage.OutputTokens)
		run.InputTokens += res.Usage.InputTokens
		run.OutputTokens += res.Usage.OutputTokens
		run.CostUSD += turnCost
		if s.cost != nil {
			// Agent spend draws down the same P-145 monthly budgets generative
			// inference does.
			s.cost.Record(run.CapabilityID, res.Usage.InputTokens, res.Usage.OutputTokens, turnCost)
		}

		act := parseAction(res.Text)
		turn := stepUsage{in: res.Usage.InputTokens, out: res.Usage.OutputTokens, cost: turnCost}

		switch act.Kind {
		case actionInvalid:
			run.Violations++
			s.observeViolation(run.CapabilityID, "invalid_action")
			if _, err := s.appendStep(ctx, run, &steps, &nextSeq, &Step{
				Kind: StepObservation, Status: StepSucceeded, Violation: true,
				Error: "invalid action: " + act.Issue,
			}, turn); err != nil {
				return err
			}

		case actionPlan:
			if _, err := s.appendStep(ctx, run, &steps, &nextSeq, &Step{
				Kind: StepPlan, Status: StepSucceeded,
				Output: map[string]any{"plan": act.Plan},
			}, turn); err != nil {
				return err
			}

		case actionToolCall:
			parked, err := s.runToolCall(ctx, run, cfg, act, &steps, &nextSeq, turn, em)
			if err != nil {
				return err
			}
			if parked {
				return nil // run is awaiting_approval; Approve/Reject resumes/ends it
			}

		case actionFinalize:
			done, err := s.runFinalize(ctx, run, cap, act, &steps, &nextSeq, turn, em)
			if err != nil {
				return err
			}
			if done {
				return nil
			}
		}

		// Persist the spend counters every turn so a crash never loses metered
		// budget, and the next guardrail check reads booked numbers.
		if run, err = s.repo.UpdateRun(ctx, run); err != nil {
			return err
		}
		run.Steps = steps
	}
}

// selectTools applies the P-206 selection budget to a run's granted tools.
//
// It never widens anything: a tool that is not offered is simply not advertised,
// and if the model asks for it by name the allowlist still resolves it — being
// unlisted is an omission, not a permission. That is why the selector can be a
// heuristic at all.
func (s *Service) selectTools(run *Run, cfg *Config, granted []*agenttool.Tool,
	history string, grounding agenttool.Grounding) []*agenttool.Tool {
	sel := agenttool.SelectTools(granted, agenttool.SelectInput{
		// The goal is what was just asked and carries full weight; the replayed
		// conversation is older evidence and is weighted down inside the selector.
		Message: compactJSON(run.Goal),
		Recent:  history,
		Pinned:  grounding.Pinned,
		Budget:  cfg.MaxToolsPerTurn,
	})
	if len(granted) > len(sel.Tools) {
		// Debug, not info: this fires on every run, and the only time anyone
		// needs it is when asking "why was my tool not offered".
		s.log.Debug("agent: tool selection applied",
			"run_id", run.ID, "granted", len(granted), "offered", len(sel.Tools),
			"budget", sel.Budget, "selected", sel.Names(), "scores", sel.Scores)
	}
	return sel.Tools
}

// guardrails returns a non-empty stop reason when a budget is exhausted. The
// order is deliberate and tested: wall time, steps, per-run cost, per-run
// tool weight, per-day cost, monthly budget.
func (s *Service) guardrails(ctx, loopCtx context.Context, run *Run, cfg *Config) string {
	if loopCtx.Err() != nil {
		return wallTimeMsg(cfg)
	}
	if run.Turns >= cfg.MaxSteps {
		return fmt.Sprintf("step budget exhausted: %d turns used of max %d", run.Turns, cfg.MaxSteps)
	}
	if cfg.MaxCostUSDPerRun != nil && run.CostUSD >= *cfg.MaxCostUSDPerRun {
		return fmt.Sprintf("per-run cost budget exhausted: $%.4f spent of max $%.4f", run.CostUSD, *cfg.MaxCostUSDPerRun)
	}
	if cfg.MaxToolCostPerRun != nil && run.ToolCostWeight >= *cfg.MaxToolCostPerRun {
		return fmt.Sprintf("per-run tool budget exhausted: weight %.2f of max %.2f", run.ToolCostWeight, *cfg.MaxToolCostPerRun)
	}
	if cfg.MaxCostUSDPerDay != nil {
		dayStart := s.now().Truncate(24 * time.Hour)
		spent, err := s.repo.CostSince(ctx, run.CapabilityID, dayStart)
		if err != nil {
			s.log.Warn("agent: day-cost read failed; not enforcing this turn", "err", err)
		} else if spent >= *cfg.MaxCostUSDPerDay {
			return fmt.Sprintf("daily cost budget exhausted: $%.4f spent today of max $%.4f", spent, *cfg.MaxCostUSDPerDay)
		}
	}
	if s.cost != nil {
		if err := s.cost.Check(ctx, run.CapabilityID); err != nil {
			return "monthly budget exhausted: " + err.Error()
		}
	}
	return ""
}

func wallTimeMsg(cfg *Config) string {
	return fmt.Sprintf("wall-time limit reached (%ds)", cfg.MaxWallTimeSeconds)
}

// runToolCall records the proposed call, dispatches it through the control
// plane, and records the outcome. Returns parked=true when the run parked for
// approval.
func (s *Service) runToolCall(ctx context.Context, run *Run, cfg *Config, act action, steps *[]*Step, nextSeq *int, turn stepUsage, em *emitter) (bool, error) {
	call := &Step{
		Kind: StepToolCall, Status: StepSucceeded,
		ToolName: act.Tool, Input: agenttool.Redact(act.Args),
	}
	call, err := s.appendStep(ctx, run, steps, nextSeq, call, turn)
	if err != nil {
		return false, err
	}

	// The tool NAME is streamed, never its arguments: args can carry the
	// product's own customer data, and this stream may terminate in that
	// customer's browser.
	em.state(PhaseCallingTool)
	em.toolCall(act.Tool)
	dispatchStart := s.now()

	spanCtx, end := s.span(ctx, "agent.tool_dispatch", map[string]string{
		"run_id": run.ID.String(), "tool": act.Tool,
	})
	outcome, err := s.tools.Dispatch(spanCtx, agenttool.DispatchRequest{
		CapabilityID:         run.CapabilityID,
		OrgID:                run.OrgID,
		WorkspaceID:          run.WorkspaceID,
		ToolName:             act.Tool,
		Args:                 act.Args,
		Invoker:              run.CreatedBy,
		AllowReversibleWrite: cfg.AllowReversibleWrite,
		DryRun:               run.EvalMode,
		Principal:            run.Principal,
		RunID:                &run.ID,
	})
	end()
	elapsed := s.now().Sub(dispatchStart).Milliseconds()
	if err != nil {
		em.toolResult(act.Tool, true, elapsed)
		return false, s.failRun(ctx, run, "tool dispatch failed: "+err.Error())
	}
	if outcome.Tool != nil {
		call.ToolID = &outcome.Tool.ID
		if _, uerr := s.repo.UpdateStep(ctx, call); uerr != nil {
			s.log.Warn("agent: record tool id", "err", uerr)
		}
	}

	switch outcome.Class {
	case agenttool.OutcomeOK:
		em.toolResult(act.Tool, false, elapsed)
		weight := 0.0
		if outcome.Tool != nil {
			weight = outcome.Tool.CostWeight
		}
		run.ToolCostWeight += weight
		_, err := s.appendStep(ctx, run, steps, nextSeq, &Step{
			Kind: StepObservation, Status: StepSucceeded,
			ToolName: act.Tool, ToolID: call.ToolID,
			Output: outcome.Output, CostWeight: weight,
		}, stepUsage{})
		return false, err

	case agenttool.OutcomeApprovalRequired:
		// Park: the EXACT proposed call is what the approver sees and what an
		// approval executes — nothing is re-derived later.
		expires := s.now().Add(time.Duration(cfg.ApprovalTTLSeconds) * time.Second)
		call.Status = StepAwaitingApproval
		call.ExpiresAt = &expires
		if _, err := s.repo.UpdateStep(ctx, call); err != nil {
			return false, err
		}
		run.Status = RunAwaitingApproval
		if _, err := s.repo.UpdateRun(ctx, run); err != nil {
			return false, err
		}
		s.log.Info("agent: run parked for approval", "run_id", run.ID, "tool", act.Tool)
		// The approver must see EXACTLY what will execute, so the parked args do
		// go out here — unlike tool_call above. This event goes to whoever holds
		// the approval, which is a Pradra principal with manage rights, not the
		// product's anonymous end user.
		em.approvalRequired(run.ID, call.ID, act.Tool, call.Input)
		return true, nil

	default:
		em.toolResult(act.Tool, true, elapsed)
		if outcome.Class.IsViolation() {
			run.Violations++
			s.observeViolation(run.CapabilityID, string(outcome.Class))
		}
		_, err := s.appendStep(ctx, run, steps, nextSeq, &Step{
			Kind: StepObservation, Status: StepSucceeded,
			ToolName: act.Tool, ToolID: call.ToolID,
			Violation: outcome.Class.IsViolation(),
			Error:     outcomeMessage(outcome),
		}, stepUsage{})
		return false, err
	}
}

// runFinalize validates the proposed outputs against the output contract. A
// valid result succeeds the run (with tool numbers pinned verbatim); an
// invalid one is recorded as a failed finalize and the loop continues — the
// agent keeps trying until it validates or a guardrail stops it. Never "best
// effort".
func (s *Service) runFinalize(ctx context.Context, run *Run, cap *ai_capability.Capability, act action, steps *[]*Step, nextSeq *int, turn stepUsage, em *emitter) (bool, error) {
	details := ai_capability.CheckValues(ai_capability.OutputFields(cap.OutputSchema), act.Outputs, "outputs.")
	if len(details) > 0 {
		msg := "output does not satisfy the contract:"
		for _, d := range details {
			msg += " " + d.Field + " " + d.Issue + ";"
		}
		_, err := s.appendStep(ctx, run, steps, nextSeq, &Step{
			Kind: StepFinalize, Status: StepFailed,
			Input: act.Outputs, Error: msg,
		}, turn)
		return false, err
	}

	outputs, pinned := verbatimOutputs(act.Outputs, cap, *steps)
	stepOut := map[string]any{"outputs": outputs}
	if len(pinned) > 0 {
		// The trace proves which numbers came verbatim from which tool.
		stepOut["verbatim_sources"] = pinned
	}
	if _, err := s.appendStep(ctx, run, steps, nextSeq, &Step{
		Kind: StepFinalize, Status: StepSucceeded,
		Input: act.Outputs, Output: stepOut,
	}, turn); err != nil {
		return false, err
	}
	run.Result = outputs
	run.Status = RunSucceeded
	if err := s.finish(ctx, run); err != nil {
		return false, err
	}
	s.recordConversationTurn(ctx, run, *steps)
	// The finalized answer is streamed as ONE delta, at the end.
	//
	// The loop's model turns are JSON actions, not prose: streaming those tokens
	// would leak the control-plane protocol to the product's end user and would
	// show them half-formed tool arguments as if they were an answer. A client
	// gets the answer through the same `delta` event either way, so one parser
	// reads both streams.
	em.delta(primaryText(cap, outputs))
	return true, nil
}

// recordConversationTurn appends this run's goal and result to its session's
// transcript, with a truncated digest of the tool results the run saw.
//
// The digest is why a follow-up like "the third one you listed" can be answered:
// the numbers lived in a tool observation, not in the prose the agent wrote back.
// Only a SUCCEEDED run is recorded — a failed run has no answer to remember, and
// writing its error as an assistant message would teach the conversation that the
// error was the answer.
//
// A recording failure is logged, not returned: the run already succeeded and its
// trace is durable, so failing it here would discard completed (possibly
// side-effecting) work over a transcript write.
func (s *Service) recordConversationTurn(ctx context.Context, run *Run, steps []*Step) {
	if run.SessionID == nil || s.convo == nil {
		return
	}
	// Observations in call order — order is what keeps the digest's truncation
	// deterministic between turns.
	var toolNames []string
	var toolOutputs []map[string]any
	for _, st := range steps {
		if st.Kind != StepObservation || st.ToolName == "" || len(st.Output) == 0 {
			continue
		}
		toolNames = append(toolNames, st.ToolName)
		toolOutputs = append(toolOutputs, st.Output)
	}
	err := s.convo.RecordTurn(ctx, *run.SessionID,
		compactJSON(run.Goal), compactJSON(run.Result),
		toolNames, toolOutputs,
		run.InputTokens, run.OutputTokens, run.CostUSD, run.ID)
	if err != nil {
		s.log.Error("agent: session turn not recorded; the conversation will not remember this run",
			"run_id", run.ID, "session_id", *run.SessionID, "err", err)
	}
}

// ── approvals ────────────────────────────────────────────────────────────────

// Approve executes a parked consequential call. The approver's RBAC
// permission is RE-CHECKED inside dispatch at approval time (never trusted
// from park time — the P-083 rule), the approval is recorded on the step, and
// the loop resumes.
func (s *Service) Approve(ctx context.Context, stepID uuid.UUID, approvedBy *uuid.UUID) (*Step, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if approvedBy == nil {
		return nil, domerr.New(domerr.CodeUnauthorized, "approval requires an authenticated principal")
	}
	step, err := s.repo.GetStep(ctx, stepID)
	if err != nil {
		return nil, err
	}
	if step.Status != StepAwaitingApproval {
		return nil, domerr.New(domerr.CodeConflict,
			"only a step awaiting approval can be approved (current: "+string(step.Status)+")")
	}
	run, err := s.repo.GetRun(ctx, step.RunID)
	if err != nil {
		return nil, err
	}
	cfg, err := s.configOrDefault(ctx, run.CapabilityID)
	if err != nil {
		return nil, err
	}

	// Execute the EXACT parked call, now carrying the approval. Dispatch
	// re-runs allowlist + args + the APPROVER's permission from scratch.
	outcome, err := s.tools.Dispatch(ctx, agenttool.DispatchRequest{
		CapabilityID:         run.CapabilityID,
		OrgID:                run.OrgID,
		WorkspaceID:          run.WorkspaceID,
		ToolName:             step.ToolName,
		Args:                 step.Input,
		Invoker:              run.CreatedBy,
		ApprovedBy:           approvedBy,
		AllowReversibleWrite: cfg.AllowReversibleWrite,
		Principal:            run.Principal,
		RunID:                &run.ID,
	})
	if err != nil {
		return nil, err
	}
	if outcome.Class == agenttool.OutcomePermissionDenied {
		// The park stands; someone with the permission can still approve.
		return nil, domerr.New(domerr.CodeForbidden, outcome.Message)
	}

	step.Status = StepApproved
	step.ApprovedBy = approvedBy
	updated, err := s.repo.UpdateStep(ctx, step)
	if err != nil {
		return nil, err
	}
	s.observeApproval(run.CapabilityID, "approved")

	// Record the execution outcome as the observation the resumed loop reads.
	obs := &Step{
		RunID: run.ID, Kind: StepObservation, Status: StepSucceeded,
		ToolName: step.ToolName, ToolID: step.ToolID,
	}
	weight := 0.0
	switch outcome.Class {
	case agenttool.OutcomeOK:
		obs.Output = outcome.Output
		if outcome.Tool != nil {
			weight = outcome.Tool.CostWeight
		}
		obs.CostWeight = weight
	default:
		obs.Error = outcomeMessage(outcome)
		obs.Violation = outcome.Class.IsViolation()
		if obs.Violation {
			run.Violations++
			s.observeViolation(run.CapabilityID, string(outcome.Class))
		}
	}
	obs.Seq = maxSeq(runStepsWith(run, updated)) + 1
	if _, err := s.repo.AppendStep(ctx, obs); err != nil {
		return nil, err
	}
	run.ToolCostWeight += weight
	run.Status = RunRunning
	if _, err := s.repo.UpdateRun(ctx, run); err != nil {
		return nil, err
	}

	// Resume in the background — the approver's request returns immediately.
	s.dispatch(ctx, run.ID, cfg)
	return updated, nil
}

// Reject discards a parked call and fails the run: an agent whose necessary
// action was refused cannot claim success.
func (s *Service) Reject(ctx context.Context, stepID uuid.UUID, reason string, by *uuid.UUID) (*Step, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	step, err := s.repo.GetStep(ctx, stepID)
	if err != nil {
		return nil, err
	}
	if step.Status != StepAwaitingApproval {
		return nil, domerr.New(domerr.CodeConflict,
			"only a step awaiting approval can be rejected (current: "+string(step.Status)+")")
	}
	if reason == "" {
		reason = "rejected by an approver"
	}
	step.Status = StepRejected
	step.ApprovedBy = by
	step.Error = reason
	updated, err := s.repo.UpdateStep(ctx, step)
	if err != nil {
		return nil, err
	}
	run, err := s.repo.GetRun(ctx, step.RunID)
	if err != nil {
		return nil, err
	}
	s.observeApproval(run.CapabilityID, "rejected")
	if !run.Status.IsTerminal() {
		run.Status = RunFailed
		run.Error = "approval rejected: " + reason
		if err := s.finish(ctx, run); err != nil {
			return nil, err
		}
	}
	return updated, nil
}

// ── helpers ──────────────────────────────────────────────────────────────────

// stepUsage carries one turn's token/cost onto the step that recorded it.
type stepUsage struct {
	in, out int
	cost    float64
}

// appendStep persists one trace entry synchronously and appends it to the
// in-memory transcript. A write failure fails the run: no trace, no run.
func (s *Service) appendStep(ctx context.Context, run *Run, steps *[]*Step, nextSeq *int, step *Step, usage stepUsage) (*Step, error) {
	step.RunID = run.ID
	step.Seq = *nextSeq
	step.InputTokens = usage.in
	step.OutputTokens = usage.out
	step.CostUSD = usage.cost
	saved, err := s.repo.AppendStep(ctx, step)
	if err != nil {
		ferr := s.failRun(ctx, run, "trace write failed: "+err.Error())
		if ferr != nil {
			return nil, ferr
		}
		return nil, err
	}
	*steps = append(*steps, saved)
	*nextSeq++
	return saved, nil
}

func (s *Service) failRun(ctx context.Context, run *Run, msg string) error {
	run.Status = RunFailed
	run.Error = msg
	if err := s.finish(ctx, run); err != nil {
		return err
	}
	return domerr.New(domerr.CodeInternal, msg)
}

func (s *Service) finish(ctx context.Context, run *Run) error {
	now := s.now()
	run.FinishedAt = &now
	out, err := s.repo.UpdateRun(ctx, run)
	if err != nil {
		return err
	}
	if s.metrics != nil && !run.EvalMode {
		s.metrics.ObserveRun(run.CapabilityID.String(), string(run.Status), run.Turns, run.CostUSD)
	}
	if s.notify != nil {
		s.notify.AgentRunFinished(ctx, out)
	}
	return nil
}

func (s *Service) priceFor(ctx context.Context, capabilityID uuid.UUID) modeladapter.Pricing {
	if s.pricing == nil {
		return modeladapter.Pricing{}
	}
	price, _, err := s.pricing.PriceForCapability(ctx, capabilityID, 0)
	if err != nil {
		s.log.Warn("agent: pricing lookup failed; recording zero cost", "capability_id", capabilityID, "err", err)
		return modeladapter.Pricing{}
	}
	return price
}

func (s *Service) span(ctx context.Context, name string, attrs map[string]string) (context.Context, func()) {
	if s.tracer == nil {
		return ctx, func() {}
	}
	return s.tracer.StartSpan(ctx, name, attrs)
}

func (s *Service) observeViolation(capabilityID uuid.UUID, kind string) {
	if s.metrics != nil {
		s.metrics.Violation(capabilityID.String(), kind)
	}
}

func (s *Service) observeApproval(capabilityID uuid.UUID, decision string) {
	if s.metrics != nil {
		s.metrics.Approval(capabilityID.String(), decision)
	}
}

func outcomeMessage(o agenttool.DispatchOutcome) string {
	msg := o.Message
	for _, d := range o.Details {
		msg += "; " + d.Field + " " + d.Issue
	}
	return msg
}

func maxSeq(steps []*Step) int {
	max := 0
	for _, s := range steps {
		if s.Seq > max {
			max = s.Seq
		}
	}
	return max
}

func runStepsWith(run *Run, extra *Step) []*Step {
	out := append([]*Step{}, run.Steps...)
	if extra != nil {
		out = append(out, extra)
	}
	return out
}
