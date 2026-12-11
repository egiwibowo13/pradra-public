package agent

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/agenttool"
	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

const defaultSweepInterval = time.Minute

// Gate checks the capability's acceptance criteria against its latest
// succeeded golden-goal evaluation (P-162 → P-051 shape). Implemented by
// *EvalService.
type Gate interface {
	Gate(ctx context.Context, capabilityID uuid.UUID) (*ai_capability.AcceptanceCheck, error)
}

// Service owns agent configs, runs, approvals, and the loop executor.
type Service struct {
	repo    Repository
	caps    CapabilitySource
	scope   ScopeResolver
	models  ModelResolver
	pricing PricingSource
	tools   ToolDispatcher
	cost    CostGuard
	metrics Metrics
	tracer  Tracer
	notify  Notifier
	gate    Gate
	convo   Conversation

	sweepInterval time.Duration
	log           *slog.Logger
	now           func() time.Time
}

// NewService builds a Service. Collaborators are wired with Set*.
func NewService(repo Repository) *Service {
	return &Service{
		repo:          repo,
		sweepInterval: defaultSweepInterval,
		log:           slog.Default(),
		now:           func() time.Time { return time.Now().UTC() },
	}
}

func (s *Service) SetCapabilitySource(c CapabilitySource) { s.caps = c }
func (s *Service) SetScopeResolver(r ScopeResolver)       { s.scope = r }
func (s *Service) SetModelResolver(m ModelResolver)       { s.models = m }
func (s *Service) SetPricingSource(p PricingSource)       { s.pricing = p }
func (s *Service) SetToolDispatcher(t ToolDispatcher)     { s.tools = t }
func (s *Service) SetCostGuard(c CostGuard)               { s.cost = c }
func (s *Service) SetMetrics(m Metrics)                   { s.metrics = m }
func (s *Service) SetTracer(t Tracer)                     { s.tracer = t }
func (s *Service) SetNotifier(n Notifier)                 { s.notify = n }
func (s *Service) SetGate(g Gate)                         { s.gate = g }

// SetConversation wires the P-204 session layer. Nil leaves runs stateless,
// exactly as before that plan.
func (s *Service) SetConversation(c Conversation) { s.convo = c }

func (s *Service) SetSweepInterval(d time.Duration) { s.sweepInterval = d }

// SetLogger overrides the default logger.
func (s *Service) SetLogger(l *slog.Logger) {
	if l != nil {
		s.log = l
	}
}

// ready reports whether the executor collaborators are wired.
func (s *Service) ready() error {
	if s.repo == nil || s.caps == nil || s.models == nil || s.tools == nil || s.scope == nil {
		return domerr.New(domerr.CodeInternal, "agent runtime is not configured")
	}
	return nil
}

// agentCapability loads a capability and refuses non-agent types.
func (s *Service) agentCapability(ctx context.Context, id uuid.UUID) (*ai_capability.Capability, error) {
	if s.caps == nil {
		return nil, domerr.New(domerr.CodeInternal, "capability lookup not configured")
	}
	cap, err := s.caps.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if !cap.Type.IsAgent() {
		return nil, domerr.New(domerr.CodeInvalidInput, "capability is not an agent type")
	}
	return cap, nil
}

// ── config ───────────────────────────────────────────────────────────────────

// GetConfig returns the capability's agent config, or the guardrail defaults
// (inactive) when none is stored yet.
func (s *Service) GetConfig(ctx context.Context, capabilityID uuid.UUID) (*Config, error) {
	if _, err := s.agentCapability(ctx, capabilityID); err != nil {
		return nil, err
	}
	return s.configOrDefault(ctx, capabilityID)
}

func (s *Service) configOrDefault(ctx context.Context, capabilityID uuid.UUID) (*Config, error) {
	cfg, err := s.repo.GetConfig(ctx, capabilityID)
	if err != nil {
		if de := domerr.As(err); de != nil && de.Code == domerr.CodeNotFound {
			return DefaultConfig(capabilityID), nil
		}
		return nil, err
	}
	return cfg, nil
}

// UpsertConfig replaces the capability's agent config after validating the
// guardrail bounds. The active flag is untouched — publish goes through
// Activate and its gate only.
func (s *Service) UpsertConfig(ctx context.Context, in UpsertConfigInput) (*Config, error) {
	if _, err := s.agentCapability(ctx, in.CapabilityID); err != nil {
		return nil, err
	}
	if err := in.Validate(); err != nil {
		return nil, err
	}
	return s.repo.UpsertConfig(ctx, in)
}

// Activate flips the publish switch after the P-162 golden-goal gate passes:
// empty criteria pass trivially; criteria with no succeeded evaluation block
// (an unevaluated agent cannot publish); a failing metric blocks with the
// reason — the P-051 gate shape, unchanged.
func (s *Service) Activate(ctx context.Context, capabilityID uuid.UUID) (*Config, error) {
	if _, err := s.agentCapability(ctx, capabilityID); err != nil {
		return nil, err
	}
	// The config must have been saved deliberately before an agent can serve —
	// activating implicit defaults would publish guardrails nobody reviewed.
	if _, err := s.repo.GetConfig(ctx, capabilityID); err != nil {
		if de := domerr.As(err); de != nil && de.Code == domerr.CodeNotFound {
			return nil, domerr.New(domerr.CodeConflict, "save the agent config before activating")
		}
		return nil, err
	}
	if s.gate != nil {
		check, err := s.gate.Gate(ctx, capabilityID)
		if err != nil {
			return nil, err
		}
		if !check.Passed {
			return nil, domerr.NewWithDetails(domerr.CodeInvalidInput,
				"agent failed the acceptance gate; evaluate it against the golden goal set first",
				gateDetails(check)...)
		}
	}
	return s.repo.SetActive(ctx, capabilityID, true)
}

// Deactivate turns API-triggered runs off. No gate — turning an agent OFF must
// never be blocked.
func (s *Service) Deactivate(ctx context.Context, capabilityID uuid.UUID) (*Config, error) {
	if _, err := s.agentCapability(ctx, capabilityID); err != nil {
		return nil, err
	}
	return s.repo.SetActive(ctx, capabilityID, false)
}

func gateDetails(check *ai_capability.AcceptanceCheck) []domerr.Detail {
	var details []domerr.Detail
	for _, r := range check.Checks {
		if r.Passed {
			continue
		}
		details = append(details, domerr.Detail{Field: r.Metric, Issue: r.Reason})
	}
	return details
}

// ── triggering ───────────────────────────────────────────────────────────────

// TriggerInput starts a run.
type TriggerInput struct {
	CapabilityID uuid.UUID
	Goal         map[string]any
	CreatedBy    *uuid.UUID
	// Principal is the caller's own end-user identity (P-200 D6). Supplied by
	// the product's server from its OWN session — never by the model, which
	// does not know and must not know who is asking.
	//
	// Ignored — and refused — when SessionID is set: a session's principal is
	// stamped once and inherited, never re-supplied per turn.
	Principal map[string]any
	// SessionID puts the run in a conversation (P-204): the goal is read in the
	// context of the transcript so far. The per-run trace is unaffected — a
	// session holds many runs and agent_steps stays the audit record.
	SessionID *uuid.UUID
	// AppContext is what the user was looking at when they asked (P-206). It is
	// matched against a registered descriptor; an UNKNOWN type is not an error —
	// the run simply proceeds ungrounded, because a product's releases and
	// Pradra's are not simultaneous.
	AppContext *agenttool.AppContext
	// EvalMode runs never execute side effects, never park for approval, and
	// bypass the active switch (an unpublished agent must be evaluable).
	EvalMode bool
}

// Trigger validates the goal against the input contract, stamps the run with
// its tenant scope and pinned model, and dispatches the loop to the
// background. Returns as soon as the run is recorded (202 + status_url).
func (s *Service) Trigger(ctx context.Context, in TriggerInput) (*Run, error) {
	run, cfg, err := s.createRun(ctx, in)
	if err != nil {
		return nil, err
	}
	s.dispatch(ctx, run.ID, cfg)
	return run, nil
}

// TriggerSync creates a run and drives the loop inline — the evaluation
// runner (P-162) scores goals synchronously.
func (s *Service) TriggerSync(ctx context.Context, in TriggerInput) (*Run, error) {
	run, _, err := s.createRun(ctx, in)
	if err != nil {
		return nil, err
	}
	if err := s.Execute(ctx, run.ID); err != nil {
		// The failure is recorded on the run row; return the row so the caller
		// reads the outcome and the trace, not just an error string.
		s.log.Warn("agent: sync run failed", "run_id", run.ID, "err", err)
	}
	return s.repo.GetRun(ctx, run.ID)
}

func (s *Service) createRun(ctx context.Context, in TriggerInput) (*Run, *Config, error) {
	if err := s.ready(); err != nil {
		return nil, nil, err
	}
	cap, err := s.agentCapability(ctx, in.CapabilityID)
	if err != nil {
		return nil, nil, err
	}
	cfg, err := s.configOrDefault(ctx, in.CapabilityID)
	if err != nil {
		return nil, nil, err
	}
	if !in.EvalMode && !cfg.Active {
		return nil, nil, domerr.New(domerr.CodeConflict,
			"agent is not active; evaluate it against its golden goal set and activate it first")
	}
	// Goal is contract-validated up front — a malformed goal never starts a
	// run (and never spends a token).
	if details := ai_capability.CheckValues(ai_capability.InputFields(cap.InputSchema), in.Goal, "goal."); len(details) > 0 {
		return nil, nil, domerr.NewWithDetails(domerr.CodeInvalidInput, "goal does not match the input contract", details...)
	}
	orgID, workspaceID, err := s.scope.ScopeOfCapability(ctx, in.CapabilityID)
	if err != nil {
		return nil, nil, err
	}
	// Session-bound runs INHERIT the session's principal (P-200 D6). A per-turn
	// principal alongside a session is refused rather than merged or ignored: if
	// it were accepted, one request in the middle of a conversation could
	// silently re-point the agent — and every tool handler it calls — at another
	// customer's data, and nothing in the transcript would show it happened.
	principal := in.Principal
	if in.SessionID != nil {
		if in.Principal != nil {
			return nil, nil, domerr.NewWithDetails(domerr.CodeInvalidInput,
				"principal is fixed by the session and cannot be supplied per run",
				domerr.Detail{Field: "principal", Issue: "omit it when session_id is set"})
		}
		if s.convo == nil {
			return nil, nil, domerr.New(domerr.CodeInvalidInput, "sessions are not enabled on this deployment")
		}
		p, perr := s.convo.SessionPrincipal(ctx, *in.SessionID, in.CapabilityID)
		if perr != nil {
			return nil, nil, perr
		}
		principal = p
	}
	// Fail fast when no model is pinned: an agent without a model cannot loop.
	_, modelID, err := s.models.ResolveForCapability(ctx, in.CapabilityID, 0)
	if err != nil {
		return nil, nil, err
	}

	// The context is sanitized ONCE, here, so what is recorded on the run is
	// exactly what grounding will later use — a resumed run cannot ground on a
	// different shape than the original did.
	var appContext *agenttool.AppContext
	if in.AppContext != nil && !in.AppContext.IsZero() {
		clean := in.AppContext.Sanitize()
		appContext = &clean
	}

	run, err := s.repo.CreateRun(ctx, &Run{
		OrgID:           orgID,
		WorkspaceID:     workspaceID,
		CapabilityID:    in.CapabilityID,
		Status:          RunQueued,
		Goal:            in.Goal,
		Principal:       principal,
		SessionID:       in.SessionID,
		AppContext:      appContext,
		ModelIdentifier: modelID,
		EvalMode:        in.EvalMode,
		CreatedBy:       in.CreatedBy,
	})
	if err != nil {
		return nil, nil, err
	}
	return run, cfg, nil
}

// dispatch runs the loop in the background, bounded by the wall-time
// guardrail (plus a grace margin so the deadline error is the loop's own).
func (s *Service) dispatch(ctx context.Context, runID uuid.UUID, cfg *Config) {
	timeout := time.Duration(cfg.MaxWallTimeSeconds)*time.Second + 30*time.Second
	go func() {
		bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
		defer cancel()
		if err := s.Execute(bg, runID); err != nil {
			s.log.Error("agent: run failed", "run_id", runID, "err", err)
		}
	}()
}

// ExecuteSync runs the loop inline — the evaluation runner (P-162) drives
// goals synchronously.
func (s *Service) ExecuteSync(ctx context.Context, runID uuid.UUID) (*Run, error) {
	if err := s.Execute(ctx, runID); err != nil {
		return nil, err
	}
	return s.repo.GetRun(ctx, runID)
}

// ── reads ────────────────────────────────────────────────────────────────────

// GetRun returns a run with its full trace.
func (s *Service) GetRun(ctx context.Context, id uuid.UUID) (*Run, error) {
	return s.repo.GetRun(ctx, id)
}

// ListRuns returns a page of a capability's run history.
func (s *Service) ListRuns(ctx context.Context, p RunListParams) ([]*Run, int, error) {
	return s.repo.ListRuns(ctx, p)
}

// PendingApprovals lists a workspace's parked consequential calls, oldest
// first — the approval queue.
func (s *Service) PendingApprovals(ctx context.Context, workspaceID uuid.UUID) ([]*PendingApproval, error) {
	if workspaceID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "workspace_id is required")
	}
	return s.repo.ListPendingApprovals(ctx, workspaceID)
}

// Health summarizes production runs over a window. Below the evidence floor
// it reports insufficient_evidence with no rates at all — sparse traffic must
// never read as healthy (P-082 rule).
func (s *Service) Health(ctx context.Context, capabilityID uuid.UUID, windowHours int) (*Health, error) {
	if _, err := s.agentCapability(ctx, capabilityID); err != nil {
		return nil, err
	}
	if windowHours <= 0 || windowHours > 24*30 {
		windowHours = 24
	}
	st, err := s.repo.HealthStats(ctx, capabilityID, s.now().Add(-time.Duration(windowHours)*time.Hour))
	if err != nil {
		return nil, err
	}
	h := &Health{CapabilityID: capabilityID, WindowHours: windowHours, Runs: st.Runs}
	if st.Runs < minHealthRuns {
		h.Status = "insufficient_evidence"
		return h, nil
	}
	h.Status = "ok"
	runs := float64(st.Runs)
	success := float64(st.Succeeded) / runs
	violation := float64(st.Violations) / runs
	approval := float64(st.ApprovedRuns) / runs
	avgCost := st.TotalCostUSD / runs
	avgTurns := float64(st.TotalTurns) / runs
	h.SuccessRate, h.ViolationRate, h.ApprovalRate, h.AvgCostUSD, h.AvgTurns =
		&success, &violation, &approval, &avgCost, &avgTurns
	return h, nil
}

// ── scheduler (approval expiry) ──────────────────────────────────────────────

// StartScheduler expires overdue approvals on a ticker until the returned
// stop function is called.
func (s *Service) StartScheduler() func() {
	if s.sweepInterval <= 0 || s.repo == nil {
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
	return func() {
		close(stop)
		<-done
	}
}

// Sweep expires parked approvals past their TTL and fails their runs — a
// parked approval must never hold a run forever (P-121 rule).
func (s *Service) Sweep(ctx context.Context) {
	expired, err := s.repo.ListExpiredApprovals(ctx, s.now())
	if err != nil {
		s.log.Error("agent: list expired approvals", "err", err)
		return
	}
	for _, step := range expired {
		step.Status = StepExpired
		step.Error = "approval TTL expired"
		if _, err := s.repo.UpdateStep(ctx, step); err != nil {
			s.log.Error("agent: expire step", "step_id", step.ID, "err", err)
			continue
		}
		run, err := s.repo.GetRun(ctx, step.RunID)
		if err != nil || run.Status.IsTerminal() {
			continue
		}
		run.Status = RunExpired
		run.Error = "approval for tool " + step.ToolName + " expired"
		s.finish(ctx, run)
	}
}
