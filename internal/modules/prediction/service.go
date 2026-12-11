package prediction

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// MetricsRecorder records per-deployment inference outcomes (P-070). status is
// a low-cardinality outcome class: success, invalid, unavailable, or error.
// Implemented by *observability.PredictionMetrics; nil means metrics are off.
type MetricsRecorder interface {
	Observe(deploymentID, capabilityID, status string, latency time.Duration)
}

const (
	statusSuccess     = "success"
	statusInvalid     = "invalid"
	statusUnavailable = "unavailable"
	statusError       = "error"
)

// BudgetGuard enforces per-capability/org token-cost budgets on the generative
// serving path (P-145). Check is a cheap synchronous gate run before inference —
// it returns a rate-limited domain error (429) when a budget is exhausted. Record
// books the spend of a served prediction asynchronously, off the request path.
// Implemented by *budget.Service; nil means budgets are not enforced.
type BudgetGuard interface {
	Check(ctx context.Context, capabilityID uuid.UUID) error
	Record(capabilityID uuid.UUID, usage TokenUsage, costUSD float64)
}

// ConversationStore is the P-204 session layer: it builds the bounded replay
// block for one turn and records the turn once it is served. Implemented by
// *session.Service — by method shape only (primitives across the seam), so
// neither module imports the other.
//
// RecordTurn is deliberately synchronous, unlike history/audit recording: a
// transcript that lands in a buffer is a transcript the next request cannot see,
// and a conversation would then lose memory nondeterministically under load.
type ConversationStore interface {
	SessionContext(ctx context.Context, sessionID, capabilityID uuid.UUID) (string, error)
	RecordTurn(ctx context.Context, sessionID uuid.UUID, userContent, assistantContent string,
		inputTokens, outputTokens int, costUSD float64) error
}

// Service is the contract-driven prediction API (P-061). It owns the live route
// registry and validates requests against each capability's contract before
// handing them to the inference runtime (P-062). It implements the deployment
// module's RouteRegistrar interface (Register/Deregister).
type Service struct {
	reg          *registry
	predictor    Predictor
	history      HistoryRecorder
	metrics      MetricsRecorder
	budget       BudgetGuard
	conversation ConversationStore
	log          *slog.Logger
}

// NewService builds a Service. Wire a CapabilitySource with SetCapabilitySource
// so routes can resolve their contract, and a Predictor (P-062) with
// SetPredictor to serve inference.
func NewService() *Service {
	return &Service{reg: newRegistry(nil), log: slog.Default()}
}

// SetLogger overrides the default logger.
func (s *Service) SetLogger(l *slog.Logger) {
	if l != nil {
		s.log = l
	}
}

// SetCapabilitySource wires the capability contract lookup used when a route is
// registered.
func (s *Service) SetCapabilitySource(c CapabilitySource) { s.reg.caps = c }

// SetPredictor wires the inference runtime (P-062).
func (s *Service) SetPredictor(p Predictor) { s.predictor = p }

// SetHistoryRecorder wires async prediction history recording (P-063). When
// nil, predictions are served but not recorded.
func (s *Service) SetHistoryRecorder(h HistoryRecorder) { s.history = h }

// SetMetrics wires per-deployment operational metrics (P-070). When nil,
// predictions are served without recording metrics.
func (s *Service) SetMetrics(m MetricsRecorder) { s.metrics = m }

// SetBudgetGuard wires generative token-cost budget enforcement (P-145). When
// nil, budgets are not enforced.
func (s *Service) SetBudgetGuard(b BudgetGuard) { s.budget = b }

// SetConversationStore wires the session layer (P-204). When nil, a request
// carrying a session_id is refused rather than served statelessly — silently
// dropping the conversation would look like the model forgetting.
func (s *Service) SetConversationStore(c ConversationStore) { s.conversation = c }

// Register adds the prediction route for a deployed capability. Called by the
// deployment service when a deployment becomes running.
func (s *Service) Register(ctx context.Context, capabilityID, deploymentID uuid.UUID, endpoint, artifactRef string) error {
	return s.reg.register(ctx, capabilityID, deploymentID, endpoint, artifactRef)
}

// Deregister removes a capability's route. Called when a deployment stops or is
// deleted.
func (s *Service) Deregister(ctx context.Context, capabilityID uuid.UUID) error {
	s.reg.deregister(capabilityID)
	return nil
}

// Routes returns the live prediction routes.
func (s *Service) Routes() []Route { return s.reg.list() }

// Predict validates a request against the capability contract and routes it to
// the inference runtime. A capability with no live route (not deployed) yields
// a not-found; a contract mismatch yields a *ValidationError with per-field
// details; a missing predictor yields ErrPredictorUnavailable.
//
// This is the stateless path and it is unchanged by P-204: it forwards a nil
// session, so no history is loaded, nothing is appended to the prompt, and no
// transcript is written. Every pre-P-204 caller keeps calling this.
func (s *Service) Predict(ctx context.Context, capabilityID uuid.UUID, inputs map[string]any, userID *uuid.UUID) (*PredictResponse, error) {
	return s.PredictInSession(ctx, capabilityID, inputs, userID, nil)
}

// PredictInSession is Predict with an optional conversation (P-204). A nil
// sessionID takes exactly the same code path as Predict — the session branches
// are all guarded on a non-nil id, so the stateless envelope and behaviour are
// byte-identical to before this plan.
//
// With a session: the bounded replay block is loaded BEFORE the model call and
// the served turn is recorded AFTER it. A session belonging to another capability
// (or another tenant) answers not-found inside the session module.
func (s *Service) PredictInSession(ctx context.Context, capabilityID uuid.UUID, inputs map[string]any, userID *uuid.UUID, sessionID *uuid.UUID) (*PredictResponse, error) {
	route, inputs, history, err := s.prepare(ctx, capabilityID, inputs, sessionID)
	if err != nil {
		return nil, err
	}
	// Time the inference so history captures serving latency, then record the
	// outcome asynchronously (success or failure) off the request path.
	start := time.Now()
	resp, err := s.predictor.Predict(ctx, PredictRequest{
		CapabilityID: capabilityID,
		Inputs:       inputs,
		Route:        route,
		SessionID:    sessionID,
		History:      history,
	})
	s.complete(ctx, route, userID, inputs, sessionID, resp, err, time.Since(start))
	return resp, err
}

// prepare runs everything that must happen BEFORE a model is called: route
// lookup, contract validation, the budget gate, and conversation replay. The
// streaming path (P-205) calls exactly this function, so a gate can never apply
// to one serving path and not the other — that is enforced by there being one
// copy of it, not by two copies being kept in agreement.
func (s *Service) prepare(ctx context.Context, capabilityID uuid.UUID, inputs map[string]any, sessionID *uuid.UUID) (Route, map[string]any, string, error) {
	route, ok := s.reg.lookup(capabilityID)
	if !ok {
		// No live route means no deployment to attribute the metric to, so this
		// path is intentionally not counted per-deployment.
		return Route{}, nil, "", domerr.New(domerr.CodeNotFound, "no active deployment for this capability")
	}
	if inputs == nil {
		inputs = map[string]any{}
	}
	// Temporal fields are canonicalized here, and the canonical values — not
	// the caller's — are what reach the runtime and the prediction history, so
	// what we recorded is exactly what the model saw (P-089).
	inputs, issues := coerceInputs(route.InputSchema, inputs)
	if len(issues) > 0 {
		s.observe(route, statusInvalid, 0)
		return Route{}, nil, "", &ValidationError{Details: issues}
	}
	if s.predictor == nil {
		s.observe(route, statusUnavailable, 0)
		return Route{}, nil, "", ErrPredictorUnavailable
	}
	// Budget gate (P-145): generative inference is metered spend, so a capability
	// or its org whose monthly budget is exhausted is hard-stopped with the
	// standard 429 BEFORE any tokens are spent. Classic ML is never gated. The
	// check is a cheap synchronous read; accounting happens async after serving.
	if s.budget != nil && route.Type.IsGenerative() {
		if err := s.budget.Check(ctx, capabilityID); err != nil {
			s.observe(route, statusError, 0)
			return Route{}, nil, "", err
		}
	}
	// Conversation replay (P-204), only when a session was named. A failure here
	// fails the turn rather than serving a silently amnesiac answer: "the model
	// forgot the last three turns" is indistinguishable from a bad model, and a
	// caller cannot detect it.
	history := ""
	if sessionID != nil {
		if s.conversation == nil {
			s.observe(route, statusError, 0)
			return Route{}, nil, "", domerr.New(domerr.CodeInvalidInput, "sessions are not enabled on this deployment")
		}
		h, herr := s.conversation.SessionContext(ctx, *sessionID, capabilityID)
		if herr != nil {
			s.observe(route, statusError, 0)
			return Route{}, nil, "", herr
		}
		history = h
	}
	return route, inputs, history, nil
}

// complete records everything that must happen AFTER a model answered: the
// operational metric, prediction history, metered spend, and the conversation
// turn. Shared with the streaming path for the same reason prepare is.
func (s *Service) complete(ctx context.Context, route Route, userID *uuid.UUID, inputs map[string]any,
	sessionID *uuid.UUID, resp *PredictResponse, err error, latency time.Duration) {
	status := statusSuccess
	if err != nil {
		status = statusError
	}
	s.observe(route, status, latency)
	s.recordHistory(route, userID, inputs, resp, err, latency)
	// Book the metered spend of a successful generative prediction (async).
	if s.budget != nil && err == nil && resp != nil && route.Type.IsGenerative() {
		s.budget.Record(route.CapabilityID, resp.Usage, resp.CostUSD)
	}
	// Record the conversation turn (P-204). Only a served turn is recorded — a
	// failed one has no answer to remember.
	if sessionID != nil && err == nil && resp != nil {
		s.recordTurn(ctx, *sessionID, route, inputs, resp)
	}
}

// recordTurn writes both halves of a served turn to the transcript.
//
// A write failure is logged and the answer is still returned. Returning a 500
// instead would charge the caller for an inference they never receive, and they
// would retry and pay again; the cost of this choice is one turn missing from the
// conversation's memory, which is why it is logged at error rather than warn.
func (s *Service) recordTurn(ctx context.Context, sessionID uuid.UUID, route Route, inputs map[string]any, resp *PredictResponse) {
	err := s.conversation.RecordTurn(ctx, sessionID,
		conversationText(inputs),
		conversationText(resp.Outputs),
		resp.Usage.InputTokens, resp.Usage.OutputTokens, resp.CostUSD)
	if err != nil {
		s.log.Error("session turn not recorded; the conversation will not remember it",
			"session_id", sessionID, "capability_id", route.CapabilityID, "err", err)
	}
}

// conversationText reduces a contract map to the text a transcript stores. A
// single string field is stored as itself — the common chat shape, where wrapping
// it in JSON would make the model read its own past answers as data structures.
// Anything else is stored as compact JSON so nothing is lost.
func conversationText(fields map[string]any) string {
	if len(fields) == 0 {
		return ""
	}
	if len(fields) == 1 {
		for _, v := range fields {
			if s, ok := v.(string); ok {
				return s
			}
		}
	}
	raw, err := json.Marshal(fields)
	if err != nil {
		return ""
	}
	return string(raw)
}

// observe records a per-deployment inference outcome when a recorder is wired.
func (s *Service) observe(route Route, status string, latency time.Duration) {
	if s.metrics == nil {
		return
	}
	s.metrics.Observe(route.DeploymentID.String(), route.CapabilityID.String(), status, latency)
}

// recordHistory enqueues a served-prediction event when a recorder is wired.
func (s *Service) recordHistory(route Route, userID *uuid.UUID, inputs map[string]any, resp *PredictResponse, err error, latency time.Duration) {
	if s.history == nil {
		return
	}
	event := HistoryEvent{
		DeploymentID: route.DeploymentID,
		CapabilityID: route.CapabilityID,
		UserID:       userID,
		Inputs:       inputs,
		LatencyMs:    int(latency.Milliseconds()),
		Status:       HistorySucceeded,
	}
	if err != nil {
		event.Status = HistoryFailed
		event.Error = err.Error()
	} else if resp != nil {
		event.Outputs = resp.Outputs
		event.InputTokens = resp.Usage.InputTokens
		event.OutputTokens = resp.Usage.OutputTokens
		event.CostUSD = resp.CostUSD
		event.RetrievedChunks = resp.RetrievedChunks
	}
	s.history.Record(event)
}
