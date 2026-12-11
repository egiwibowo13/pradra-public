package agenttool

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// The dispatch collaborators are the narrowest interfaces each backing needs,
// implemented by adapters in cmd/aiforge — the standard structural-typing seam.

// Predictor scores a capability through the SAME contract-validated prediction
// path the real-time endpoint uses (validated, recorded to history, metered).
type Predictor interface {
	Predict(ctx context.Context, capabilityID uuid.UUID, inputs map[string]any) (map[string]any, error)
}

// DatasetStatsSource returns read-only statistics of a dataset in a workspace
// (row counts, columns, latest version). A dataset outside the workspace
// answers not-found.
type DatasetStatsSource interface {
	Stats(ctx context.Context, workspaceID, datasetID uuid.UUID) (map[string]any, error)
}

// DocumentSearcher searches ONE pinned knowledge source and returns its
// passages with citations (P-203). Implemented by *knowledge.Service — only
// primitives cross, so neither module imports the other.
//
// The workspace is passed on EVERY call and re-checked there: a source outside
// it answers not-found, so a tool row that somehow named another workspace's
// source still cannot read it.
type DocumentSearcher interface {
	SearchDocuments(ctx context.Context, workspaceID, sourceID uuid.UUID, sourceVersion int, query, mode string) (map[string]any, error)
}

// ConnectorSyncer triggers a P-085 connector sync. Credentials stay inside the
// connector module; the returned map carries only sync/dataset references. A
// connector outside the workspace answers not-found.
type ConnectorSyncer interface {
	Sync(ctx context.Context, connectorID, workspaceID uuid.UUID) (map[string]any, error)
}

// PluginToolRunner runs an org plugin as a tool in the isolated plugin runtime
// (P-122). Optional: the platform ships without it wired until the plugin
// runtime grows a tool op.
type PluginToolRunner interface {
	Run(ctx context.Context, workspaceID uuid.UUID, name string, version int, args map[string]any) (map[string]any, error)
}

// ExternalInvoker runs a tool in the DEVELOPER's own process and returns its
// result (P-201). Implemented by *toolworker.Service. The invoker blocks until
// the developer's code answers, the caller's context deadline passes, or the
// job exhausts its attempts — every one of those is an OUTCOME for the loop,
// never an infrastructure error.
//
// The dependency runs ONE WAY: toolworker imports this package (for the call
// and manifest vocabulary, which is genuinely shared), and this package imports
// nothing from toolworker — *toolworker.Service satisfies this interface by
// method shape, the same seam used by Predictor/ConnectorSyncer and by
// secretstore in P-148. The registry therefore stays testable, and buildable,
// without a queue.
type ExternalInvoker interface {
	Invoke(ctx context.Context, req ExternalCall) (map[string]any, error)
}

// ExternalCall is one gated tool call handed to the developer's worker. It is
// built AFTER the four policy steps have passed — a call that reaches here has
// already been allow-listed, schema-validated, permission-checked and
// side-effect-gated.
type ExternalCall struct {
	OrgID uuid.UUID
	// Pool is the worker pool name from backing_ref.
	Pool string

	ToolID   uuid.UUID
	ToolName string
	Args     map[string]any

	// Retryable is true only for read_only tools. A write tool that died
	// mid-flight is never re-sent: Pradra cannot know whether the side effect
	// already landed, and a blind retry could mean refunding twice.
	Retryable bool

	// Principal is the caller-supplied opaque tenant/user blob (P-200 D6). It
	// reaches the handler as ctx.principal and is the only sound way for the
	// developer to scope data per end-customer — model-supplied args are not,
	// because the model neither knows nor should know who is asking.
	Principal map[string]any
	// RunID correlates the job with the agent run for the trace.
	RunID *uuid.UUID
}

// PermissionChecker is the RBAC seam (the httpserver.Authorizer shape,
// implemented by *rbac.Service): may user perform action:resource in the org?
type PermissionChecker interface {
	Check(ctx context.Context, userID uuid.UUID, action, resource string, scopeIDs []uuid.UUID) (bool, error)
}

// OutcomeClass classifies a dispatch result for the agent loop. Policy
// refusals are OUTCOMES, not errors: the loop records them as observations
// (or parks for approval) and the model adapts — an invalid call is never
// executed as a guess (P-160 acceptance).
type OutcomeClass string

const (
	// OutcomeOK: the tool ran; Output carries its result.
	OutcomeOK OutcomeClass = "ok"
	// OutcomeApprovalRequired: consequential tool with no recorded approval —
	// the run must park in awaiting_approval (P-161).
	OutcomeApprovalRequired OutcomeClass = "approval_required"
	// OutcomeNotAllowed: unknown/ungranted/disabled tool, or a side-effect
	// class the capability has not opted into. A guardrail violation.
	OutcomeNotAllowed OutcomeClass = "not_allowed"
	// OutcomeInvalidArgs: args failed the tool's input schema. A guardrail
	// violation; nothing executed.
	OutcomeInvalidArgs OutcomeClass = "invalid_args"
	// OutcomePermissionDenied: the invoker (or approver) lacks the tool's
	// required RBAC permission. A guardrail violation.
	OutcomePermissionDenied OutcomeClass = "permission_denied"
	// OutcomeNotExecuted: deliberately skipped (evaluation dry-run). Not a
	// violation.
	OutcomeNotExecuted OutcomeClass = "not_executed"
	// OutcomeFailed: the backing executed and failed (or is not wired). Not a
	// violation — the failure text is the observation.
	OutcomeFailed OutcomeClass = "failed"
)

// IsViolation reports whether the class counts as a guardrail violation.
func (c OutcomeClass) IsViolation() bool {
	switch c {
	case OutcomeNotAllowed, OutcomeInvalidArgs, OutcomePermissionDenied:
		return true
	}
	return false
}

// DispatchRequest is one proposed tool call from an agent run.
type DispatchRequest struct {
	// CapabilityID is the AGENT capability whose allowlist applies.
	CapabilityID uuid.UUID
	OrgID        uuid.UUID
	WorkspaceID  uuid.UUID

	ToolName string
	Args     map[string]any

	// Invoker is the run's creator; their permission is checked at dispatch.
	Invoker *uuid.UUID
	// ApprovedBy, when set, records a human approval: it authorizes a
	// consequential tool AND is the principal whose permission is re-checked
	// (re-validated at approval time, the P-083 rule).
	ApprovedBy *uuid.UUID
	// AllowReversibleWrite is the capability config's opt-in.
	AllowReversibleWrite bool
	// DryRun (evaluation mode): side-effectful tools are not executed.
	DryRun bool

	// Principal is the product's own end-user identity (P-200 D6), supplied by
	// the caller and forwarded verbatim to external tools. Never rendered into
	// a prompt, never offered as a tool argument.
	Principal map[string]any
	// RunID is the agent run this call belongs to, for job correlation.
	RunID *uuid.UUID
}

// DispatchOutcome is the control plane's answer to a proposed call.
type DispatchOutcome struct {
	Class   OutcomeClass    `json:"class"`
	Tool    *Tool           `json:"-"`
	Output  map[string]any  `json:"output,omitempty"`
	Message string          `json:"message,omitempty"`
	Details []domerr.Detail `json:"details,omitempty"`
}

// Dispatch resolves, validates, gates, and executes one tool call. The error
// return is for infrastructure failures only (e.g. the registry read failed);
// every policy decision is a typed outcome.
func (s *Service) Dispatch(ctx context.Context, req DispatchRequest) (DispatchOutcome, error) {
	// 1. Allowlist: unknown and ungranted are the same answer, so an agent
	// cannot probe the registry beyond its grants.
	tool, err := s.repo.GetGranted(ctx, req.CapabilityID, req.ToolName)
	if err != nil {
		if de := domerr.As(err); de != nil && de.Code == domerr.CodeNotFound {
			return DispatchOutcome{Class: OutcomeNotAllowed,
				Message: "tool " + req.ToolName + " is not granted to this capability"}, nil
		}
		return DispatchOutcome{}, err
	}
	if tool.Status != StatusEnabled {
		return DispatchOutcome{Class: OutcomeNotAllowed, Tool: tool,
			Message: "tool " + tool.Name + " is disabled"}, nil
	}
	// Defense in depth: a grant row is validated at write time, but a tool that
	// somehow crossed tenants must still never dispatch.
	if req.OrgID != (uuid.UUID{}) && tool.OrgID != req.OrgID {
		return DispatchOutcome{Class: OutcomeNotAllowed,
			Message: "tool " + req.ToolName + " is not granted to this capability"}, nil
	}

	// 2. Args against the input schema — BEFORE anything executes.
	if details := ai_capability.CheckValues(ai_capability.InputFields(tool.InputSchema), req.Args, "args."); len(details) > 0 {
		return DispatchOutcome{Class: OutcomeInvalidArgs, Tool: tool,
			Message: "tool args do not match the input schema", Details: details}, nil
	}

	// 3. RBAC: the invoker must hold the tool's declared permission. At
	// approval time the APPROVER is the principal re-checked — approving is
	// exercising the permission.
	if out, denied := s.checkPermission(ctx, tool, req); denied {
		return out, nil
	}

	// 4. Side-effect gate.
	switch tool.SideEffect {
	case Consequential:
		if req.DryRun {
			return DispatchOutcome{Class: OutcomeNotExecuted, Tool: tool,
				Message: "consequential tool " + tool.Name + " is not executed during evaluation"}, nil
		}
		if req.ApprovedBy == nil {
			return DispatchOutcome{Class: OutcomeApprovalRequired, Tool: tool,
				Message: "consequential tool " + tool.Name + " requires human approval"}, nil
		}
	case ReversibleWrite:
		if req.DryRun {
			return DispatchOutcome{Class: OutcomeNotExecuted, Tool: tool,
				Message: "write tool " + tool.Name + " is not executed during evaluation"}, nil
		}
		if !req.AllowReversibleWrite {
			return DispatchOutcome{Class: OutcomeNotAllowed, Tool: tool,
				Message: "reversible_write tools are not enabled for this agent capability"}, nil
		}
	}

	// 5. Execute the backing. A backing failure is an observation for the
	// loop, not an infra error.
	output, err := s.execute(ctx, tool, req)
	if err != nil {
		return DispatchOutcome{Class: OutcomeFailed, Tool: tool, Message: err.Error()}, nil
	}
	return DispatchOutcome{Class: OutcomeOK, Tool: tool, Output: Redact(output)}, nil
}

// checkPermission enforces the tool's optional RBAC permission. Returns the
// denial outcome and true when denied.
func (s *Service) checkPermission(ctx context.Context, tool *Tool, req DispatchRequest) (DispatchOutcome, bool) {
	if tool.Permission == "" || s.authz == nil {
		return DispatchOutcome{}, false
	}
	principal := req.Invoker
	if req.ApprovedBy != nil {
		principal = req.ApprovedBy
	}
	if principal == nil {
		return DispatchOutcome{Class: OutcomePermissionDenied, Tool: tool,
			Message: "tool " + tool.Name + " requires permission " + tool.Permission + " and the run has no principal"}, true
	}
	parts := strings.SplitN(tool.Permission, ":", 2)
	ok, err := s.authz.Check(ctx, *principal, parts[0], parts[1], []uuid.UUID{tool.OrgID})
	if err != nil {
		s.log.Warn("agenttool: permission check failed; denying", "tool", tool.Name, "err", err)
		ok = false
	}
	if !ok {
		return DispatchOutcome{Class: OutcomePermissionDenied, Tool: tool,
			Message: "permission " + tool.Permission + " is required to call tool " + tool.Name}, true
	}
	return DispatchOutcome{}, false
}

// execute runs the tool's backing.
func (s *Service) execute(ctx context.Context, tool *Tool, req DispatchRequest) (map[string]any, error) {
	switch tool.Backing {
	case BackingNative:
		return s.executeNative(ctx, tool, req)
	case BackingConnector:
		if s.connector == nil {
			return nil, domerr.New(domerr.CodeInternal, "connector tools are not configured")
		}
		connectorID, err := refUUID(tool.BackingRef, "connector_id")
		if err != nil {
			return nil, domerr.New(domerr.CodeInternal, "tool backing_ref has no connector_id")
		}
		return s.connector.Sync(ctx, connectorID, req.WorkspaceID)
	case BackingExternal:
		// Two transports, one definition. The choice is configuration; nothing
		// about the tool, its gates or its trace changes with it.
		if transport, _ := tool.BackingRef["transport"].(string); Transport(transport) == TransportWebhook {
			return s.executeWebhook(ctx, tool, req)
		}
		if s.external == nil {
			return nil, domerr.New(domerr.CodeInternal, "external tools are not configured")
		}
		pool, _ := tool.BackingRef["pool"].(string)
		if pool == "" {
			return nil, domerr.New(domerr.CodeInternal, "tool backing_ref has no pool")
		}
		return s.external.Invoke(ctx, ExternalCall{
			OrgID:    tool.OrgID,
			Pool:     pool,
			ToolID:   tool.ID,
			ToolName: tool.Name,
			Args:     req.Args,
			// Only a read-only call may be re-sent after a worker dies.
			Retryable: tool.SideEffect == ReadOnly,
			Principal: req.Principal,
			RunID:     req.RunID,
		})
	case BackingPlugin:
		if s.plugins == nil {
			// The P-144 posture: the seam is enforced and tested; the backend is
			// wired when the isolated plugin runtime grows a tool op.
			return nil, domerr.New(domerr.CodeInternal,
				"plugin tool execution is not yet available on this deployment")
		}
		name, _ := tool.BackingRef["name"].(string)
		version := 0
		if v, ok := tool.BackingRef["version"].(float64); ok {
			version = int(v)
		}
		return s.plugins.Run(ctx, req.WorkspaceID, name, version, req.Args)
	}
	return nil, domerr.New(domerr.CodeInternal, "unknown tool backing")
}

func (s *Service) executeNative(ctx context.Context, tool *Tool, req DispatchRequest) (map[string]any, error) {
	kind, _ := tool.BackingRef["kind"].(string)
	switch kind {
	case NativePredict:
		if s.predictor == nil {
			return nil, domerr.New(domerr.CodeInternal, "prediction tools are not configured")
		}
		target, err := refUUID(tool.BackingRef, "capability_id")
		if err != nil {
			return nil, domerr.New(domerr.CodeInternal, "tool backing_ref has no capability_id")
		}
		return s.predictor.Predict(ctx, target, req.Args)
	case NativeDatasetStats:
		if s.datasets == nil {
			return nil, domerr.New(domerr.CodeInternal, "dataset stats tools are not configured")
		}
		datasetID, err := refUUID(req.Args, "dataset_id")
		if err != nil {
			return nil, domerr.New(domerr.CodeInvalidInput, "args.dataset_id must be a dataset UUID")
		}
		return s.datasets.Stats(ctx, req.WorkspaceID, datasetID)
	case NativeKnowledgeSearch:
		if s.documents == nil {
			return nil, domerr.New(domerr.CodeInternal, "knowledge search tools are not configured")
		}
		sourceID, err := refUUID(tool.BackingRef, "source_id")
		if err != nil {
			return nil, domerr.New(domerr.CodeInternal, "tool backing_ref has no source_id")
		}
		// An optional pinned version in the ref: absent means the source's
		// current version, which is the right default for a tool a human
		// configures and re-points by editing the tool, not by redeploying.
		version := 0
		if v, ok := tool.BackingRef["source_version"].(float64); ok {
			version = int(v)
		}
		query, _ := req.Args["query"].(string)
		mode, _ := req.Args["mode"].(string)
		return s.documents.SearchDocuments(ctx, req.WorkspaceID, sourceID, version, query, mode)
	}
	return nil, domerr.New(domerr.CodeInternal, "unknown native tool kind")
}

// redactedKeys are output keys whose values are never shown to the model or
// stored in the trace, wherever they appear. Backings are designed not to
// return credentials at all (P-085: they never leave the connector module);
// this is the belt-and-braces layer on top.
var redactedKeys = []string{
	"password", "secret", "token", "api_key", "apikey", "credential", "authorization",
	"access_key", "secret_key", "private_key",
}

// Redact returns a copy of m with credential-shaped keys masked, recursively.
func Redact(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		if isRedactedKey(k) {
			out[k] = "[redacted]"
			continue
		}
		if nested, ok := v.(map[string]any); ok {
			out[k] = Redact(nested)
			continue
		}
		out[k] = v
	}
	return out
}

func isRedactedKey(k string) bool {
	lk := strings.ToLower(k)
	for _, r := range redactedKeys {
		if strings.Contains(lk, r) {
			return true
		}
	}
	return false
}
