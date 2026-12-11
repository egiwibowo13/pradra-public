package agent

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/agenttool"
	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// MountRoutes registers the agent runtime + evaluation routes. Direct
// registration per §6.3 — the /capabilities prefix is shared with
// ai_capability, capability_binding, generative, agenttool.
func MountRoutes(r chi.Router, svc *Service, eval *EvalService) {
	h := &handlers{svc: svc, eval: eval}

	r.Get("/capabilities/{id}/agent-config", h.getConfig)
	r.Put("/capabilities/{id}/agent-config", h.putConfig)
	r.Post("/capabilities/{id}/agent-config/activate", h.activate)
	r.Post("/capabilities/{id}/agent-config/deactivate", h.deactivate)

	r.Post("/capabilities/{id}/agent-runs", h.trigger)
	// The streaming twin (P-205): the same trigger, watched live over SSE.
	// Registered under /agents/… rather than /capabilities/… because chi panics
	// when two modules Route() the same prefix (§6.3) and because a stream is a
	// verb on the agent, not another sub-resource of the capability.
	r.Post("/agents/{capability}/runs/stream", h.triggerStream)
	r.Get("/capabilities/{id}/agent-runs", h.listRuns)
	r.Get("/agent-runs/{id}", h.getRun)
	r.Post("/agent-steps/{id}/approve", h.approve)
	r.Post("/agent-steps/{id}/reject", h.reject)
	r.Get("/agent-approvals", h.pendingApprovals)
	r.Get("/capabilities/{id}/agent-health", h.health)

	r.Post("/capabilities/{id}/agent-golden-sets", h.createGoldenSet)
	r.Get("/capabilities/{id}/agent-golden-sets", h.listGoldenSets)
	r.Post("/capabilities/{id}/agent-golden-sets/{version}/activate", h.activateGoldenSet)
	r.Post("/capabilities/{id}/agent-evaluations", h.runEval)
	r.Get("/capabilities/{id}/agent-evaluations", h.listEvals)
	r.Get("/agent-evaluations/{id}", h.getEval)
}

type handlers struct {
	svc  *Service
	eval *EvalService
}

type pageMeta struct {
	Number     int `json:"number"`
	Size       int `json:"size"`
	TotalPages int `json:"total_pages"`
	TotalItems int `json:"total_items"`
}

type configResponse struct {
	Data *Config `json:"data"`
}

type runResponse struct {
	Data *Run `json:"data"`
}

type runListResponse struct {
	Data []*Run   `json:"data"`
	Page pageMeta `json:"page"`
}

type stepResponse struct {
	Data *Step `json:"data"`
}

type approvalListResponse struct {
	Data []*PendingApproval `json:"data"`
}

type healthResponse struct {
	Data *Health `json:"data"`
}

type goldenSetResponse struct {
	Data *GoldenSet `json:"data"`
}

type goldenSetListResponse struct {
	Data []*GoldenSet `json:"data"`
}

type evalRunResponse struct {
	Data *EvalRun `json:"data"`
}

type evalRunListResponse struct {
	Data []*EvalRun `json:"data"`
	Page pageMeta   `json:"page"`
}

// ── config ───────────────────────────────────────────────────────────────────

func (h *handlers) getConfig(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseID(w, r, "capability id")
	if !ok {
		return
	}
	cfg, err := h.svc.GetConfig(r.Context(), capID)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, configResponse{Data: cfg})
}

type configRequest struct {
	SystemPrompt         string   `json:"system_prompt,omitempty"`
	MaxSteps             int      `json:"max_steps"`
	MaxWallTimeSeconds   int      `json:"max_wall_time_seconds"`
	MaxCostUSDPerRun     *float64 `json:"max_cost_usd_per_run,omitempty"`
	MaxCostUSDPerDay     *float64 `json:"max_cost_usd_per_day,omitempty"`
	MaxToolCostPerRun    *float64 `json:"max_tool_cost_per_run,omitempty"`
	AllowReversibleWrite bool     `json:"allow_reversible_write,omitempty"`
	ApprovalTTLSeconds   int      `json:"approval_ttl_seconds,omitempty"`
	MemoryEnabled        bool     `json:"memory_enabled,omitempty"`
}

func (h *handlers) putConfig(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseID(w, r, "capability id")
	if !ok {
		return
	}
	var req configRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return
	}
	if req.ApprovalTTLSeconds == 0 {
		req.ApprovalTTLSeconds = 86400
	}
	cfg, err := h.svc.UpsertConfig(r.Context(), UpsertConfigInput{
		CapabilityID:         capID,
		SystemPrompt:         req.SystemPrompt,
		MaxSteps:             req.MaxSteps,
		MaxWallTimeSeconds:   req.MaxWallTimeSeconds,
		MaxCostUSDPerRun:     req.MaxCostUSDPerRun,
		MaxCostUSDPerDay:     req.MaxCostUSDPerDay,
		MaxToolCostPerRun:    req.MaxToolCostPerRun,
		AllowReversibleWrite: req.AllowReversibleWrite,
		ApprovalTTLSeconds:   req.ApprovalTTLSeconds,
		MemoryEnabled:        req.MemoryEnabled,
		UpdatedBy:            principalID(r),
	})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, configResponse{Data: cfg})
}

func (h *handlers) activate(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseID(w, r, "capability id")
	if !ok {
		return
	}
	cfg, err := h.svc.Activate(r.Context(), capID)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, configResponse{Data: cfg})
}

func (h *handlers) deactivate(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseID(w, r, "capability id")
	if !ok {
		return
	}
	cfg, err := h.svc.Deactivate(r.Context(), capID)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, configResponse{Data: cfg})
}

// ── runs ─────────────────────────────────────────────────────────────────────

type triggerRequest struct {
	Goal map[string]any `json:"goal"`
	// Principal is the CALLER's own end-user identity (P-200 D6) — a product
	// embedding Pradra passes its customer/user here, from its own session.
	// Pradra stores and forwards it verbatim and never interprets it; it is
	// not, and must not be used as, a Pradra authorization input.
	//
	// Omit it when session_id is set: the session's principal is stamped once and
	// inherited, and supplying one here is refused rather than merged.
	Principal map[string]any `json:"principal,omitempty"`
	// SessionID reads the goal in the context of an existing conversation
	// (P-204). Omitting it is the pre-P-204 request in full.
	SessionID string `json:"session_id,omitempty"`
	// AppContext is what the user is looking at (P-206): a context type the
	// product registered, an optional record id, and optional filters.
	//
	// Note what is NOT here: a label, a title, a description — any free text the
	// client could write. Such a field would be client-controlled text placed in
	// a prompt. The model names the record from the digest, which came out of a
	// tool.
	AppContext *agenttool.AppContext `json:"app_context,omitempty"`
}

func (h *handlers) trigger(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseID(w, r, "capability id")
	if !ok {
		return
	}
	var req triggerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return
	}
	var sessionID *uuid.UUID
	if req.SessionID != "" {
		sid, serr := uuid.Parse(req.SessionID)
		if serr != nil {
			httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
				"invalid session_id: must be a UUID")
			return
		}
		sessionID = &sid
	}
	run, err := h.svc.Trigger(r.Context(), TriggerInput{
		CapabilityID: capID, Goal: req.Goal, Principal: req.Principal,
		SessionID: sessionID, AppContext: req.AppContext, CreatedBy: principalID(r),
	})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	// Long-running op: 202 + the run to poll (docs/22).
	writeJSON(w, http.StatusAccepted, runResponse{Data: run})
}

// triggerStream starts a run and streams its progress (P-205).
//
// Request-shape failures answer as ordinary HTTP errors before the stream
// opens; everything after that is a terminal `error` event, because the 200
// status line is already on the wire by then.
//
// The stream closes as soon as the run reaches a terminal state OR parks for
// approval — a parked run may wait a day for a human, and holding a socket open
// for that is not a stream, it is a leak. The client polls or reconnects; the
// `approval_required` event carries the step id it needs.
func (h *handlers) triggerStream(w http.ResponseWriter, r *http.Request) {
	capID, err := uuid.Parse(chi.URLParam(r, "capability"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid capability: must be a UUID")
		return
	}
	var req triggerRequest
	if derr := json.NewDecoder(r.Body).Decode(&req); derr != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return
	}
	var sessionID *uuid.UUID
	if req.SessionID != "" {
		sid, serr := uuid.Parse(req.SessionID)
		if serr != nil {
			httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
				"invalid session_id: must be a UUID")
			return
		}
		sessionID = &sid
	}
	sse, ok := httpserver.NewSSE(w, r)
	if !ok {
		return
	}
	stopKeepAlive := sse.KeepAlive(httpserver.DefaultKeepAlive)
	defer stopKeepAlive()

	run, rerr := h.svc.TriggerStream(r.Context(), TriggerInput{
		CapabilityID: capID, Goal: req.Goal, Principal: req.Principal,
		SessionID: sessionID, AppContext: req.AppContext, CreatedBy: principalID(r),
	}, &sseEmitter{sse: sse})
	if rerr != nil {
		if !sse.Disconnected() {
			sse.SendError(r, rerr)
		}
		return
	}
	done := httpserver.DoneEvent{
		CapabilityID: run.CapabilityID.String(),
		RunID:        run.ID.String(),
		Status:       string(run.Status),
		Outputs:      run.Result,
		Usage: &httpserver.StreamUsage{
			InputTokens:  run.InputTokens,
			OutputTokens: run.OutputTokens,
		},
		CostUSD: run.CostUSD,
	}
	if run.SessionID != nil {
		done.SessionID = run.SessionID.String()
	}
	if run.Status == RunFailed || run.Status == RunExpired {
		// A run that ended badly is reported as an error event, not as a `done`
		// with a quiet status field a client could miss.
		_ = sse.Send(httpserver.EventError, httpserver.ErrorEvent{
			Code:      string(httpserver.CodeInternal),
			Message:   run.Error,
			RequestID: httpserver.RequestIDFromContext(r.Context()),
		})
		return
	}
	_ = sse.Send(httpserver.EventDone, done)
}

// sseEmitter adapts the SSE writer to the executor's RunEmitter. Emit failures
// are swallowed here and nowhere else: the loop must not learn that its audience
// left.
type sseEmitter struct{ sse *httpserver.SSE }

func (e *sseEmitter) State(phase string) {
	_ = e.sse.Send(httpserver.EventState, httpserver.StateEvent{Phase: phase})
}

func (e *sseEmitter) ToolCall(tool string) {
	_ = e.sse.Send(httpserver.EventToolCall, httpserver.ToolCallEvent{Tool: tool})
}

func (e *sseEmitter) ToolResult(tool string, isError bool, durationMs int64) {
	_ = e.sse.Send(httpserver.EventToolResult, httpserver.ToolResultEvent{
		Tool: tool, IsError: isError, DurationMs: durationMs,
	})
}

func (e *sseEmitter) ApprovalRequired(runID, stepID uuid.UUID, tool string, args map[string]any) {
	_ = e.sse.Send(httpserver.EventApprovalRequired, httpserver.ApprovalRequiredEvent{
		RunID: runID.String(), StepID: stepID.String(), Tool: tool, Args: args,
	})
}

func (e *sseEmitter) Delta(text string) {
	_ = e.sse.Send(httpserver.EventDelta, httpserver.DeltaEvent{Text: text})
}

func (h *handlers) listRuns(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseID(w, r, "capability id")
	if !ok {
		return
	}
	p := RunListParams{CapabilityID: capID, Status: RunStatus(r.URL.Query().Get("status"))}
	p.Page, _ = strconv.Atoi(r.URL.Query().Get("page"))
	p.PageSize, _ = strconv.Atoi(r.URL.Query().Get("page_size"))
	runs, total, err := h.svc.ListRuns(r.Context(), p)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	p.Normalize()
	writeJSON(w, http.StatusOK, runListResponse{
		Data: runs,
		Page: pageMeta{Number: p.Page, Size: p.PageSize, TotalItems: total, TotalPages: totalPages(total, p.PageSize)},
	})
}

func (h *handlers) getRun(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "run id")
	if !ok {
		return
	}
	run, err := h.svc.GetRun(r.Context(), id)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, runResponse{Data: run})
}

func (h *handlers) approve(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "step id")
	if !ok {
		return
	}
	step, err := h.svc.Approve(r.Context(), id, principalID(r))
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, stepResponse{Data: step})
}

type rejectRequest struct {
	Reason string `json:"reason,omitempty"`
}

func (h *handlers) reject(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "step id")
	if !ok {
		return
	}
	var req rejectRequest
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	step, err := h.svc.Reject(r.Context(), id, req.Reason, principalID(r))
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, stepResponse{Data: step})
}

func (h *handlers) pendingApprovals(w http.ResponseWriter, r *http.Request) {
	wsID, err := uuid.Parse(r.URL.Query().Get("workspace_id"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"workspace_id query parameter is required and must be a UUID")
		return
	}
	out, err := h.svc.PendingApprovals(r.Context(), wsID)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, approvalListResponse{Data: out})
}

func (h *handlers) health(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseID(w, r, "capability id")
	if !ok {
		return
	}
	hours, _ := strconv.Atoi(r.URL.Query().Get("window_hours"))
	out, err := h.svc.Health(r.Context(), capID, hours)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, healthResponse{Data: out})
}

// ── evaluation ───────────────────────────────────────────────────────────────

type goldenSetRequest struct {
	Description string       `json:"description,omitempty"`
	Goals       []GoldenGoal `json:"goals"`
	Activate    bool         `json:"activate,omitempty"`
}

func (h *handlers) createGoldenSet(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseID(w, r, "capability id")
	if !ok {
		return
	}
	var req goldenSetRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return
	}
	set, err := h.eval.CreateGoldenSet(r.Context(), CreateGoldenSetInput{
		CapabilityID: capID, Description: req.Description, Goals: req.Goals,
		Activate: req.Activate, CreatedBy: principalID(r),
	})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, goldenSetResponse{Data: set})
}

func (h *handlers) listGoldenSets(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseID(w, r, "capability id")
	if !ok {
		return
	}
	sets, err := h.eval.ListGoldenSets(r.Context(), capID)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, goldenSetListResponse{Data: sets})
}

func (h *handlers) activateGoldenSet(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseID(w, r, "capability id")
	if !ok {
		return
	}
	version, err := strconv.Atoi(chi.URLParam(r, "version"))
	if err != nil || version < 1 {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid version: must be a positive integer")
		return
	}
	set, aerr := h.eval.ActivateGoldenSet(r.Context(), capID, version)
	if aerr != nil {
		httpserver.WriteDomainError(w, r, aerr)
		return
	}
	writeJSON(w, http.StatusOK, goldenSetResponse{Data: set})
}

// runEval is synchronous, like the generative evaluation runner (P-142): each
// goal is a bounded agent run, and the caller gets the scored report back.
func (h *handlers) runEval(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseID(w, r, "capability id")
	if !ok {
		return
	}
	run, err := h.eval.Run(r.Context(), capID)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, evalRunResponse{Data: run})
}

func (h *handlers) getEval(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "evaluation run id")
	if !ok {
		return
	}
	run, err := h.eval.GetEvalRun(r.Context(), id)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, evalRunResponse{Data: run})
}

func (h *handlers) listEvals(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseID(w, r, "capability id")
	if !ok {
		return
	}
	p := EvalListParams{CapabilityID: capID}
	p.Page, _ = strconv.Atoi(r.URL.Query().Get("page"))
	p.PageSize, _ = strconv.Atoi(r.URL.Query().Get("page_size"))
	runs, total, err := h.eval.ListEvalRuns(r.Context(), p)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	p.Normalize()
	writeJSON(w, http.StatusOK, evalRunListResponse{
		Data: runs,
		Page: pageMeta{Number: p.Page, Size: p.PageSize, TotalItems: total, TotalPages: totalPages(total, p.PageSize)},
	})
}

// ── helpers ──────────────────────────────────────────────────────────────────

func parseID(w http.ResponseWriter, r *http.Request, label string) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid "+label+": must be a UUID")
		return uuid.UUID{}, false
	}
	return id, true
}

func principalID(r *http.Request) *uuid.UUID {
	p := httpserver.PrincipalFromContext(r.Context())
	id, err := uuid.Parse(p.UserID)
	if err != nil {
		return nil
	}
	return &id
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func totalPages(total, pageSize int) int {
	if pageSize <= 0 || total <= 0 {
		return 0
	}
	return (total + pageSize - 1) / pageSize
}
