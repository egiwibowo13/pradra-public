package prediction

import (
	"encoding/json"
	stderrors "errors"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// MountRoutes registers the prediction routes. A single static route dispatches
// by capability id against the live route registry, so "dynamic registration"
// gates which capabilities are servable without mutating the running router.
func MountRoutes(r chi.Router, svc *Service) {
	h := &handlers{svc: svc}
	r.Post("/predict/{capability}", h.predict)
	// The streaming twin (P-205). Same body, same auth, same gates — only the
	// transport differs, so a product can move one call to SSE without changing
	// anything else about how it talks to Pradra.
	r.Post("/predict/{capability}/stream", h.predictStream)
	r.Get("/predict", h.listRoutes)
}

// MountHistoryRoutes registers the prediction history query endpoint. Mounted
// separately so the history service can be wired independently of inference.
func MountHistoryRoutes(r chi.Router, svc *HistoryService) {
	h := &historyHandlers{svc: svc}
	r.Get("/deployments/{id}/history", h.list)
}

type handlers struct {
	svc *Service
}

type predictRequest struct {
	Inputs map[string]any `json:"inputs"`
	// SessionID opts one call into a conversation (P-204). Omitting it is the
	// pre-P-204 request in full — same body, same envelope, same statelessness.
	SessionID string `json:"session_id,omitempty"`
}

type predictResponse struct {
	Data *PredictResponse `json:"data"`
}

type routesResponse struct {
	Data []Route `json:"data"`
}

func (h *handlers) predict(w http.ResponseWriter, r *http.Request) {
	call, ok := parsePredictCall(w, r)
	if !ok {
		return
	}
	resp, err := h.svc.PredictInSession(r.Context(), call.capID, call.req.Inputs, call.userID, call.sessionID)
	if err != nil {
		writePredictError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, predictResponse{Data: resp})
}

// predictCall is one parsed prediction request. Both transports parse through
// the same function so a rule like "a malformed session_id is refused, never
// ignored" cannot hold on one endpoint and lapse on the other.
type predictCall struct {
	capID     uuid.UUID
	userID    *uuid.UUID
	sessionID *uuid.UUID
	req       predictRequest
}

func parsePredictCall(w http.ResponseWriter, r *http.Request) (predictCall, bool) {
	var call predictCall
	// Capability access check: the /api/v1 auth middleware authenticates the
	// caller; require a resolved principal before serving inference so an
	// unauthenticated request never reaches a model.
	principal := httpserver.PrincipalFromContext(r.Context())
	if principal.UserID == "" {
		httpserver.WriteError(w, r, http.StatusUnauthorized, httpserver.CodeUnauthorized,
			"authentication required")
		return call, false
	}
	capID, err := uuid.Parse(chi.URLParam(r, "capability"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid capability: must be a UUID")
		return call, false
	}
	call.capID = capID
	if err := json.NewDecoder(r.Body).Decode(&call.req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return call, false
	}
	if uid, perr := uuid.Parse(principal.UserID); perr == nil {
		call.userID = &uid
	}
	// A malformed session_id is refused rather than ignored: serving statelessly
	// when the caller asked for a conversation looks exactly like the model
	// forgetting, and the caller has no way to tell the difference.
	if call.req.SessionID != "" {
		sid, serr := uuid.Parse(call.req.SessionID)
		if serr != nil {
			httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
				"invalid session_id: must be a UUID")
			return call, false
		}
		call.sessionID = &sid
	}
	return call, true
}

// predictStream serves the same prediction over SSE (P-205).
//
// Request-shape failures (no auth, bad UUID, bad JSON) answer with an ordinary
// HTTP error, BEFORE the stream opens — a client should not have to parse an
// event stream to learn its body was malformed. Everything after the stream is
// open is reported as a terminal `error` event carrying the same code the JSON
// endpoint would have returned, because the status line is already sent by then.
func (h *handlers) predictStream(w http.ResponseWriter, r *http.Request) {
	call, ok := parsePredictCall(w, r)
	if !ok {
		return
	}
	sse, ok := httpserver.NewSSE(w, r)
	if !ok {
		return
	}
	stopKeepAlive := sse.KeepAlive(httpserver.DefaultKeepAlive)
	defer stopKeepAlive()

	resp, err := h.svc.PredictStreamInSession(r.Context(), call.capID, call.req.Inputs,
		call.userID, call.sessionID, &sseSink{sse: sse})
	if err != nil || resp == nil {
		// A vanished client is not an error to report to it.
		if !sse.Disconnected() {
			sse.SendError(r, streamError(err))
		}
		return
	}
	done := httpserver.DoneEvent{
		CapabilityID: resp.CapabilityID.String(),
		Status:       "succeeded",
		Outputs:      resp.Outputs,
		Usage: &httpserver.StreamUsage{
			InputTokens:  resp.Usage.InputTokens,
			OutputTokens: resp.Usage.OutputTokens,
		},
		CostUSD:         resp.CostUSD,
		ContentFiltered: contentFiltered(resp.Outputs),
	}
	if call.sessionID != nil {
		done.SessionID = call.sessionID.String()
	}
	_ = sse.Send(httpserver.EventDone, done)
}

// sseSink adapts the SSE writer to the service's StreamSink. It is the only
// place the serving path knows it is talking to a browser rather than to a
// buffer.
type sseSink struct{ sse *httpserver.SSE }

func (s *sseSink) State(phase string) error {
	return s.sse.Send(httpserver.EventState, httpserver.StateEvent{Phase: phase})
}

func (s *sseSink) Delta(text string) error {
	return s.sse.Send(httpserver.EventDelta, httpserver.DeltaEvent{Text: text})
}

// contentFiltered reports whether the answer was withheld or truncated by the
// P-142 filter, reading the same marker key the non-streaming outputs carry.
func contentFiltered(outputs map[string]any) bool {
	v, _ := outputs["content_filtered"].(bool)
	return v
}

// streamError converts the two prediction-specific error types into domain
// errors so the streamed payload carries the same code the JSON envelope would.
func streamError(err error) error {
	if err == nil {
		return domerr.New(domerr.CodeInternal, "the prediction produced no response")
	}
	var verr *ValidationError
	if stderrors.As(err, &verr) {
		details := make([]domerr.Detail, 0, len(verr.Details))
		for _, d := range verr.Details {
			details = append(details, domerr.Detail{Field: d.Field, Issue: d.Issue})
		}
		return domerr.NewWithDetails(domerr.CodeInvalidInput,
			"input does not match capability contract", details...)
	}
	if stderrors.Is(err, ErrPredictorUnavailable) {
		return domerr.New(domerr.CodeModelUnavailable, "prediction runtime not available for this capability")
	}
	return err
}

func (h *handlers) listRoutes(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, routesResponse{Data: h.svc.Routes()})
}

// writePredictError maps prediction-specific errors to the public envelope:
// contract mismatch → 422 with field details, missing runtime → 503, and any
// domain error via the shared mapper.
func writePredictError(w http.ResponseWriter, r *http.Request, err error) {
	var verr *ValidationError
	if stderrors.As(err, &verr) {
		details := make([]httpserver.ErrorDetail, 0, len(verr.Details))
		for _, d := range verr.Details {
			details = append(details, httpserver.ErrorDetail{Field: d.Field, Issue: d.Issue})
		}
		httpserver.WriteError(w, r, http.StatusUnprocessableEntity, httpserver.CodeValidation,
			"input does not match capability contract", details...)
		return
	}
	if stderrors.Is(err, ErrPredictorUnavailable) {
		httpserver.WriteError(w, r, http.StatusServiceUnavailable, httpserver.CodeModelUnavailable,
			"prediction runtime not available for this capability")
		return
	}
	httpserver.WriteDomainError(w, r, err)
}

type historyHandlers struct {
	svc *HistoryService
}

type Page struct {
	Number     int `json:"number"`
	Size       int `json:"size"`
	TotalPages int `json:"total_pages"`
	TotalItems int `json:"total_items"`
}

type historyListResponse struct {
	Data []*HistoryEvent `json:"data"`
	Page Page            `json:"page"`
}

func (h *historyHandlers) list(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid id: must be a UUID")
		return
	}
	q := HistoryQuery{
		DeploymentID: id,
		Page:         atoiOrDefault(r.URL.Query().Get("page"), 1),
		PageSize:     atoiOrDefault(r.URL.Query().Get("page_size"), 20),
	}
	if v := r.URL.Query().Get("from"); v != "" {
		t, perr := time.Parse(time.RFC3339, v)
		if perr != nil {
			httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
				"invalid from: must be RFC3339")
			return
		}
		q.From = &t
	}
	if v := r.URL.Query().Get("to"); v != "" {
		t, perr := time.Parse(time.RFC3339, v)
		if perr != nil {
			httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
				"invalid to: must be RFC3339")
			return
		}
		q.To = &t
	}
	items, total, err := h.svc.List(r.Context(), q)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	q.Normalize()
	pages := 0
	if total > 0 {
		pages = (total + q.PageSize - 1) / q.PageSize
	}
	if items == nil {
		items = []*HistoryEvent{}
	}
	writeJSON(w, http.StatusOK, historyListResponse{
		Data: items,
		Page: Page{Number: q.Page, Size: q.PageSize, TotalPages: pages, TotalItems: total},
	})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func atoiOrDefault(s string, def int) int {
	if s == "" {
		return def
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 {
		return def
	}
	return n
}
