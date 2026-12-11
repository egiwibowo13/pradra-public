package agent

import (
	"context"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/agenttool"
	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	"github.com/aiforge/aiforge/internal/modules/modeladapter"
)

// The agent module orchestrates through narrow interfaces wired in
// cmd/aiforge (the retraining/workflow pattern). agenttool and modeladapter
// types cross the seam directly — the same way generative shares
// modeladapter's — because the proposed-call/outcome vocabulary IS the
// contract between loop and registry.

// CapabilitySource reads a capability (type + input/output contract).
// Implemented by *ai_capability.Service.
type CapabilitySource interface {
	Get(ctx context.Context, id uuid.UUID) (*ai_capability.Capability, error)
}

// ScopeResolver resolves a capability's workspace and org (capability →
// solution → workspace → org) so a run is tenant-stamped at trigger.
type ScopeResolver interface {
	ScopeOfCapability(ctx context.Context, capabilityID uuid.UUID) (orgID, workspaceID uuid.UUID, err error)
}

// ModelResolver resolves the pinned runtime adapter and the EXACT pinned
// model identifier for a capability (P-140). Implemented by
// *modeladapter.Service.
type ModelResolver interface {
	ResolveForCapability(ctx context.Context, capabilityID uuid.UUID, version int) (modeladapter.Adapter, string, error)
}

// PricingSource returns a capability's token pricing (P-145). Implemented by
// *modeladapter.Service. Optional: nil records tokens at zero cost.
type PricingSource interface {
	PriceForCapability(ctx context.Context, capabilityID uuid.UUID, version int) (modeladapter.Pricing, bool, error)
}

// ToolDispatcher executes proposed tool calls on the control-plane side of
// the seam. Implemented by *agenttool.Service.
type ToolDispatcher interface {
	Dispatch(ctx context.Context, req agenttool.DispatchRequest) (agenttool.DispatchOutcome, error)
	GrantedTools(ctx context.Context, capabilityID uuid.UUID) ([]*agenttool.Tool, error)
	// Ground prefetches what the user is looking at (P-206) and returns the
	// prompt block plus the tools to pin in the selector budget. It runs the
	// prefetch through the SAME Dispatch above, so grounding is not a side door
	// around any gate. Every failure is soft: an empty grounding means the turn
	// proceeds without it.
	Ground(ctx context.Context, req agenttool.GroundRequest) agenttool.Grounding
}

// CostGuard is the shared P-145 monthly budget: Check hard-stops a run whose
// capability/org budget is spent; Record books each model call's spend so
// agent runs draw down the same budgets generative inference does.
// Implemented in main over *budget.Service. Optional.
type CostGuard interface {
	Check(ctx context.Context, capabilityID uuid.UUID) error
	Record(capabilityID uuid.UUID, inputTokens, outputTokens int, costUSD float64)
}

// Metrics publishes agent monitoring signals (P-162). Implemented by
// *observability.AgentMetrics. Optional.
type Metrics interface {
	ObserveRun(capabilityID, status string, turns int, costUSD float64)
	Violation(capabilityID, kind string)
	Approval(capabilityID, decision string)
}

// Tracer opens one span per step so traces ride the existing OTel pipeline.
// Implemented in main over the observability package. Optional.
type Tracer interface {
	StartSpan(ctx context.Context, name string, attrs map[string]string) (context.Context, func())
}

// Notifier reports a run's terminal outcome (the retraining/workflow logging
// notifier posture).
type Notifier interface {
	AgentRunFinished(ctx context.Context, run *Run)
}

// Conversation is the P-204 session layer, wired in main over the session
// service. Only primitives cross the seam, so neither module imports the other.
//
// SessionPrincipal is what makes D6 hold across a conversation: a session-bound
// run INHERITS the session's stamped principal instead of reading one off the
// request, so turn five cannot re-point the agent at another customer's data.
//
// RecordTurn is synchronous — a transcript is conversation state, not telemetry.
// toolNames and toolOutputs are parallel, in call order: order is what makes the
// digest's truncation deterministic between turns, so it must survive the seam.
type Conversation interface {
	SessionContext(ctx context.Context, sessionID, capabilityID uuid.UUID) (string, error)
	SessionPrincipal(ctx context.Context, sessionID, capabilityID uuid.UUID) (map[string]any, error)
	RecordTurn(ctx context.Context, sessionID uuid.UUID, userContent, assistantContent string,
		toolNames []string, toolOutputs []map[string]any,
		inputTokens, outputTokens int, costUSD float64, runID uuid.UUID) error
}
