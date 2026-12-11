package agent

import (
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/agenttool"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Config is a capability's agent configuration + guardrails.
type Config struct {
	CapabilityID uuid.UUID `json:"capability_id"`
	SystemPrompt string    `json:"system_prompt"`

	MaxSteps           int      `json:"max_steps"`
	MaxWallTimeSeconds int      `json:"max_wall_time_seconds"`
	MaxCostUSDPerRun   *float64 `json:"max_cost_usd_per_run,omitempty"`
	MaxCostUSDPerDay   *float64 `json:"max_cost_usd_per_day,omitempty"`
	MaxToolCostPerRun  *float64 `json:"max_tool_cost_per_run,omitempty"`

	AllowReversibleWrite bool `json:"allow_reversible_write"`
	ApprovalTTLSeconds   int  `json:"approval_ttl_seconds"`
	MemoryEnabled        bool `json:"memory_enabled"`

	// MaxToolsPerTurn caps how many tool manifests reach the model (P-206). Zero
	// means the platform default — read as a literal cap it would mute every
	// existing agent the moment the column appeared.
	MaxToolsPerTurn int `json:"max_tools_per_turn"`

	Active    bool       `json:"active"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	UpdatedBy *uuid.UUID `json:"updated_by,omitempty"`
}

// DefaultConfig returns the conservative guardrail defaults for a capability
// that has not saved a config yet.
func DefaultConfig(capabilityID uuid.UUID) *Config {
	return &Config{
		CapabilityID:       capabilityID,
		MaxSteps:           10,
		MaxWallTimeSeconds: 300,
		ApprovalTTLSeconds: 86400,
	}
}

// UpsertConfigInput replaces a capability's agent config. The active flag is
// NOT settable here — activation goes through the evaluation gate.
type UpsertConfigInput struct {
	CapabilityID uuid.UUID
	SystemPrompt string

	MaxSteps           int
	MaxWallTimeSeconds int
	MaxCostUSDPerRun   *float64
	MaxCostUSDPerDay   *float64
	MaxToolCostPerRun  *float64

	AllowReversibleWrite bool
	ApprovalTTLSeconds   int
	MemoryEnabled        bool
	MaxToolsPerTurn      int

	UpdatedBy *uuid.UUID
}

// Validate applies the save-time guardrail bounds (mirrors the DB CHECKs so a
// violation is a 422 with details, not a bare constraint error).
func (in *UpsertConfigInput) Validate() error {
	var details []domerr.Detail
	if in.MaxSteps <= 0 || in.MaxSteps > 100 {
		details = append(details, domerr.Detail{Field: "max_steps", Issue: "must be between 1 and 100"})
	}
	if in.MaxWallTimeSeconds <= 0 || in.MaxWallTimeSeconds > 3600 {
		details = append(details, domerr.Detail{Field: "max_wall_time_seconds", Issue: "must be between 1 and 3600"})
	}
	if in.ApprovalTTLSeconds <= 0 {
		details = append(details, domerr.Detail{Field: "approval_ttl_seconds", Issue: "must be positive"})
	}
	if in.MaxToolsPerTurn < 0 || in.MaxToolsPerTurn > 50 {
		details = append(details, domerr.Detail{Field: "max_tools_per_turn",
			Issue: "must be between 0 (platform default) and 50"})
	}
	for _, f := range []struct {
		v    *float64
		name string
	}{
		{in.MaxCostUSDPerRun, "max_cost_usd_per_run"},
		{in.MaxCostUSDPerDay, "max_cost_usd_per_day"},
		{in.MaxToolCostPerRun, "max_tool_cost_per_run"},
	} {
		if f.v != nil && *f.v <= 0 {
			details = append(details, domerr.Detail{Field: f.name, Issue: "must be positive (omit for uncapped)"})
		}
	}
	if len(details) > 0 {
		return domerr.NewWithDetails(domerr.CodeInvalidInput, "invalid agent config", details...)
	}
	return nil
}

// RunStatus is where a run sits (workflow vocabulary, P-121/P-083).
type RunStatus string

const (
	RunQueued           RunStatus = "queued"
	RunRunning          RunStatus = "running"
	RunAwaitingApproval RunStatus = "awaiting_approval"
	RunSucceeded        RunStatus = "succeeded"
	RunFailed           RunStatus = "failed"
	RunExpired          RunStatus = "expired"
	RunCancelled        RunStatus = "cancelled"
)

// IsTerminal reports whether the status is final.
func (s RunStatus) IsTerminal() bool {
	switch s {
	case RunSucceeded, RunFailed, RunExpired, RunCancelled:
		return true
	}
	return false
}

// Run is one goal-shaped agent execution.
type Run struct {
	ID           uuid.UUID `json:"id"`
	OrgID        uuid.UUID `json:"org_id"`
	WorkspaceID  uuid.UUID `json:"workspace_id"`
	CapabilityID uuid.UUID `json:"capability_id"`
	Status       RunStatus `json:"status"`

	Goal   map[string]any `json:"goal"`
	Result map[string]any `json:"result,omitempty"`

	// Principal is the CALLER's own end-user identity (P-200 D6): an opaque
	// blob Pradra never interprets, forwarded to every external tool dispatch
	// so a product can scope per customer. It is deliberately absent from
	// everything the model sees — see buildPrompt.
	//
	// When the run belongs to a session it is INHERITED from that session and a
	// per-request principal is refused, so a conversation cannot be re-pointed at
	// another customer's data on turn five.
	Principal map[string]any `json:"principal,omitempty"`

	// SessionID is the conversation this run belongs to (P-204), or nil. A
	// session is a layer ABOVE runs: many runs per session, and this run's trace
	// in agent_steps stays the audit source of truth either way.
	SessionID *uuid.UUID `json:"session_id,omitempty"`

	// AppContext is what the user was looking at when they asked (P-206),
	// exactly as the product described it. Recorded so a run resumed after an
	// approval re-grounds on the same record, and so the trace shows the screen
	// the question came from. It never carries a client-supplied label — the
	// API has no field for one, because free text from a client would be text
	// injected into a prompt.
	AppContext *agenttool.AppContext `json:"app_context,omitempty"`

	ModelIdentifier string `json:"model_identifier,omitempty"`
	EvalMode        bool   `json:"eval_mode"`

	Turns          int     `json:"turns"`
	InputTokens    int     `json:"input_tokens"`
	OutputTokens   int     `json:"output_tokens"`
	CostUSD        float64 `json:"cost_usd"`
	ToolCostWeight float64 `json:"tool_cost_weight"`
	Violations     int     `json:"violations"`

	Error string `json:"error,omitempty"`

	CreatedBy  *uuid.UUID `json:"created_by,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`

	// Steps is the trace, populated on a detail read.
	Steps []*Step `json:"steps,omitempty"`
}

// StepKind is what one trace entry records.
type StepKind string

const (
	StepPlan        StepKind = "plan"
	StepToolCall    StepKind = "tool_call"
	StepObservation StepKind = "observation"
	StepFinalize    StepKind = "finalize"
)

// StepStatus is a step's state. succeeded is the normal case; the approval
// states apply to consequential tool_call steps only.
type StepStatus string

const (
	StepSucceeded        StepStatus = "succeeded"
	StepFailed           StepStatus = "failed"
	StepAwaitingApproval StepStatus = "awaiting_approval"
	StepApproved         StepStatus = "approved"
	StepRejected         StepStatus = "rejected"
	StepExpired          StepStatus = "expired"
)

// Step is one trace entry of a run.
type Step struct {
	ID     uuid.UUID  `json:"id"`
	RunID  uuid.UUID  `json:"run_id"`
	Seq    int        `json:"seq"`
	Kind   StepKind   `json:"kind"`
	Status StepStatus `json:"status"`

	ToolID   *uuid.UUID `json:"tool_id,omitempty"`
	ToolName string     `json:"tool_name,omitempty"`

	Input  map[string]any `json:"input,omitempty"`
	Output map[string]any `json:"output,omitempty"`

	InputTokens  int     `json:"input_tokens"`
	OutputTokens int     `json:"output_tokens"`
	CostWeight   float64 `json:"cost_weight"`
	CostUSD      float64 `json:"cost_usd"`
	Violation    bool    `json:"violation"`
	Error        string  `json:"error,omitempty"`

	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
	ApprovedBy *uuid.UUID `json:"approved_by,omitempty"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// RunListParams paginates a capability's run history.
type RunListParams struct {
	CapabilityID uuid.UUID
	Status       RunStatus
	Page         int
	PageSize     int
}

// Normalize applies defaults and clamps bounds.
func (p *RunListParams) Normalize() {
	if p.Page < 1 {
		p.Page = 1
	}
	if p.PageSize < 1 {
		p.PageSize = 20
	}
	if p.PageSize > 100 {
		p.PageSize = 100
	}
}

// Offset returns the SQL offset for the normalized page.
func (p RunListParams) Offset() int { return (p.Page - 1) * p.PageSize }

// PendingApproval is one parked consequential call for the approval queue: the
// exact proposed call plus enough context to find its run and trace.
type PendingApproval struct {
	Step         *Step          `json:"step"`
	RunID        uuid.UUID      `json:"run_id"`
	CapabilityID uuid.UUID      `json:"capability_id"`
	WorkspaceID  uuid.UUID      `json:"workspace_id"`
	Goal         map[string]any `json:"goal"`
}

// Health is the production-monitoring summary of an agent capability over a
// window. Sparse traffic yields insufficient_evidence, never fabricated
// health (the P-082 rule).
type Health struct {
	CapabilityID  uuid.UUID `json:"capability_id"`
	WindowHours   int       `json:"window_hours"`
	Status        string    `json:"status"` // ok | insufficient_evidence
	Runs          int       `json:"runs"`
	SuccessRate   *float64  `json:"success_rate,omitempty"`
	ViolationRate *float64  `json:"violation_rate,omitempty"`
	ApprovalRate  *float64  `json:"approval_rate,omitempty"`
	AvgCostUSD    *float64  `json:"avg_cost_usd,omitempty"`
	AvgTurns      *float64  `json:"avg_turns,omitempty"`
}

// minHealthRuns is the evidence floor below which health is not asserted.
const minHealthRuns = 5
