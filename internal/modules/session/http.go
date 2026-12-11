package session

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// MountRoutes registers the session routes. Routes are registered directly (not
// via r.Route) so the shared /capabilities prefix does not panic chi (§6.3).
func MountRoutes(r chi.Router, svc *Service) {
	h := &handlers{svc: svc}
	r.Post("/sessions", h.create)
	r.Get("/sessions", h.list)
	r.Get("/sessions/{id}", h.get)
	r.Patch("/sessions/{id}", h.update)
	r.Delete("/sessions/{id}", h.delete)
	r.Post("/sessions/{id}/messages", h.sendMessage)
	r.Get("/sessions/{id}/messages", h.listMessages)
}

type handlers struct {
	svc *Service
}

type Page struct {
	Number     int `json:"number"`
	Size       int `json:"size"`
	TotalPages int `json:"total_pages"`
	TotalItems int `json:"total_items"`
}

type sessionResponse struct {
	Data *Session `json:"data"`
}

type sessionListResponse struct {
	Data []*Session `json:"data"`
	Page Page       `json:"page"`
}

type messageListResponse struct {
	Data []*Message `json:"data"`
	Page Page       `json:"page"`
}

type turnResponse struct {
	Data turnData `json:"data"`
}

type turnData struct {
	SessionID uuid.UUID      `json:"session_id"`
	Outputs   map[string]any `json:"outputs,omitempty"`
	// Status is "succeeded" for a synchronous generative turn, "accepted" when an
	// agent run was started and must be polled — the same asynchrony the
	// session-less agent endpoint has, not a new one.
	Status string `json:"status"`
}

type createRequest struct {
	CapabilityID string `json:"capability_id"`
	ExternalRef  string `json:"external_ref,omitempty"`
	Title        string `json:"title,omitempty"`
	// Principal is the CALLER's own end-user identity (P-200 D6), stamped once
	// here. There is deliberately no way to change it later: a client that could
	// would be able to re-point a live conversation at another customer's data
	// mid-stream. Pradra stores and forwards it verbatim, never interprets it,
	// and never renders it into a prompt.
	Principal map[string]any `json:"principal,omitempty"`
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) {
	var req createRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return
	}
	capID, err := uuid.Parse(req.CapabilityID)
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid capability_id: must be a UUID")
		return
	}
	sess, err := h.svc.Create(r.Context(), CreateInput{
		CapabilityID: capID,
		ExternalRef:  req.ExternalRef,
		Title:        req.Title,
		Principal:    req.Principal,
		UserID:       principalUserID(r),
	})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, sessionResponse{Data: sess})
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	p := ListParams{
		ExternalRef: q.Get("external_ref"),
		Status:      Status(q.Get("status")),
	}
	if v := q.Get("capability_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
				"invalid capability_id: must be a UUID")
			return
		}
		p.CapabilityID = id
	}
	if v := q.Get("workspace_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
				"invalid workspace_id: must be a UUID")
			return
		}
		p.WorkspaceID = id
	}
	p.Page, _ = strconv.Atoi(q.Get("page"))
	p.PageSize, _ = strconv.Atoi(q.Get("page_size"))

	items, total, err := h.svc.List(r.Context(), p)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	p.Normalize()
	writeJSON(w, http.StatusOK, sessionListResponse{
		Data: items,
		Page: Page{Number: p.Page, Size: p.PageSize, TotalItems: total, TotalPages: totalPages(total, p.PageSize)},
	})
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	sess, err := h.svc.Get(r.Context(), id)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, sessionResponse{Data: sess})
}

// updateRequest carries only what may change. principal is absent on purpose —
// see createRequest. Sending it here is a client bug, and it is refused loudly
// rather than ignored quietly: silently dropping it would let a caller believe a
// conversation had been re-scoped when it had not.
type updateRequest struct {
	Title     *string         `json:"title,omitempty"`
	Status    *Status         `json:"status,omitempty"`
	Principal *map[string]any `json:"principal,omitempty"`
}

func (h *handlers) update(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	var req updateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return
	}
	if req.Principal != nil {
		httpserver.WriteError(w, r, http.StatusUnprocessableEntity, httpserver.CodeValidation,
			"principal is immutable for the lifetime of a session; open a new session to converse as a different end user",
			httpserver.ErrorDetail{Field: "principal", Issue: "cannot be changed after the session is created"})
		return
	}
	sess, err := h.svc.Update(r.Context(), UpdateInput{SessionID: id, Title: req.Title, Status: req.Status})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, sessionResponse{Data: sess})
}

func (h *handlers) delete(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	if err := h.svc.Delete(r.Context(), id); err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// sendRequest is one conversational turn. inputs are the capability's contract
// fields (for an agent capability they are the goal) — the same body /predict
// takes, so a chat client and a stateless client speak the same contract.
type sendRequest struct {
	Inputs map[string]any `json:"inputs"`
}

func (h *handlers) sendMessage(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	var req sendRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return
	}
	outputs, async, err := h.svc.Respond(r.Context(), id, req.Inputs, principalUserID(r))
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	if async {
		// An agent turn is a run: 202 + poll, exactly as POST
		// /capabilities/{id}/agent-runs behaves without a session (docs/22).
		writeJSON(w, http.StatusAccepted, turnResponse{
			Data: turnData{SessionID: id, Outputs: outputs, Status: "accepted"},
		})
		return
	}
	writeJSON(w, http.StatusOK, turnResponse{
		Data: turnData{SessionID: id, Outputs: outputs, Status: "succeeded"},
	})
}

func (h *handlers) listMessages(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	p := MessageListParams{SessionID: id}
	p.Page, _ = strconv.Atoi(r.URL.Query().Get("page"))
	p.PageSize, _ = strconv.Atoi(r.URL.Query().Get("page_size"))
	items, total, err := h.svc.ListMessages(r.Context(), p)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	p.Normalize()
	writeJSON(w, http.StatusOK, messageListResponse{
		Data: items,
		Page: Page{Number: p.Page, Size: p.PageSize, TotalItems: total, TotalPages: totalPages(total, p.PageSize)},
	})
}

// ── helpers ──────────────────────────────────────────────────────────────────

func parseID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid session id: must be a UUID")
		return uuid.UUID{}, false
	}
	return id, true
}

// principalUserID is the authenticated PRADRA user (not the D6 principal, which
// is the calling product's own end user and never comes from our auth context).
func principalUserID(r *http.Request) *uuid.UUID {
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
