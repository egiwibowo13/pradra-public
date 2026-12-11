package workflow

import (
	"encoding/json"
	stderrors "errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// MountRoutes registers the workflow routes. Registered directly rather than in
// a shared r.Route() block, per §6.3 (chi panics on a shared prefix).
func MountRoutes(r chi.Router, svc *Service) {
	h := &handlers{svc: svc}
	r.Post("/workflows", h.create)
	r.Get("/workflows", h.list)
	r.Get("/workflows/{id}", h.get)
	r.Put("/workflows/{id}", h.update)
	r.Delete("/workflows/{id}", h.delete)

	r.Post("/workflows/{id}/runs", h.trigger)
	r.Get("/workflows/{id}/runs", h.listRuns)

	r.Get("/workflow-runs/{id}", h.getRun)

	r.Post("/workflow-step-runs/{id}/approve", h.approve)
	r.Post("/workflow-step-runs/{id}/reject", h.reject)
}

type handlers struct {
	svc *Service
}

type workflowResponse struct {
	Data *Workflow `json:"data"`
}

type workflowListResponse struct {
	Data []*Workflow `json:"data"`
	Page pageMeta    `json:"page"`
}

type runResponse struct {
	Data *Run `json:"data"`
}

type runListResponse struct {
	Data []*Run   `json:"data"`
	Page pageMeta `json:"page"`
}

type stepRunResponse struct {
	Data *StepRun `json:"data"`
}

type pageMeta struct {
	Number     int `json:"number"`
	Size       int `json:"size"`
	TotalPages int `json:"total_pages"`
	TotalItems int `json:"total_items"`
}

type upsertRequest struct {
	WorkspaceID             uuid.UUID  `json:"workspace_id"`
	Name                    string     `json:"name"`
	Description             string     `json:"description"`
	Definition              Definition `json:"definition"`
	ScheduleEnabled         bool       `json:"schedule_enabled"`
	ScheduleIntervalSeconds *int64     `json:"schedule_interval_seconds,omitempty"`
}

func (req upsertRequest) toInput(r *http.Request) UpsertInput {
	return UpsertInput{
		WorkspaceID:             req.WorkspaceID,
		Name:                    req.Name,
		Description:             req.Description,
		Definition:              req.Definition,
		ScheduleEnabled:         req.ScheduleEnabled,
		ScheduleIntervalSeconds: req.ScheduleIntervalSeconds,
		UpdatedBy:               principalID(r),
	}
}

type triggerRequest struct {
	Input map[string]any `json:"input,omitempty"`
}

type rejectRequest struct {
	Reason string `json:"reason,omitempty"`
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) {
	var req upsertRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return
	}
	wf, err := h.svc.Create(r.Context(), req.toInput(r))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, workflowResponse{Data: wf})
}

func (h *handlers) update(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	var req upsertRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return
	}
	wf, err := h.svc.Update(r.Context(), id, req.toInput(r))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, workflowResponse{Data: wf})
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	wsID, err := uuid.Parse(r.URL.Query().Get("workspace_id"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid or missing workspace_id query parameter")
		return
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	size, _ := strconv.Atoi(r.URL.Query().Get("page_size"))
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = 20
	}
	items, total, err := h.svc.List(r.Context(), wsID, page, size)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, workflowListResponse{
		Data: items,
		Page: pageMeta{Number: page, Size: size, TotalItems: total, TotalPages: totalPages(total, size)},
	})
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	wf, err := h.svc.Get(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, workflowResponse{Data: wf})
}

func (h *handlers) delete(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	if err := h.svc.Delete(r.Context(), id); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// trigger starts a run. 202 + the run: the pipeline runs in the background and
// the caller polls the run for progress (docs/22).
func (h *handlers) trigger(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	var req triggerRequest
	if r.Body != nil && r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
			return
		}
	}
	run, err := h.svc.Trigger(r.Context(), TriggerInput{
		WorkflowID: id,
		Trigger:    RunTriggerAPI,
		Input:      req.Input,
		CreatedBy:  principalID(r),
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, runResponse{Data: run})
}

func (h *handlers) listRuns(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	p := RunListParams{WorkflowID: id, Status: RunStatus(r.URL.Query().Get("status"))}
	p.Page, _ = strconv.Atoi(r.URL.Query().Get("page"))
	p.PageSize, _ = strconv.Atoi(r.URL.Query().Get("page_size"))
	p.Normalize()
	runs, total, err := h.svc.ListRuns(r.Context(), p)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, runListResponse{
		Data: runs,
		Page: pageMeta{Number: p.Page, Size: p.PageSize, TotalItems: total, TotalPages: totalPages(total, p.PageSize)},
	})
}

func (h *handlers) getRun(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	run, err := h.svc.GetRun(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, runResponse{Data: run})
}

func (h *handlers) approve(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	sr, err := h.svc.Approve(r.Context(), id, principalID(r))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, stepRunResponse{Data: sr})
}

func (h *handlers) reject(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	var req rejectRequest
	if r.Body != nil && r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
			return
		}
	}
	sr, err := h.svc.Reject(r.Context(), id, req.Reason, principalID(r))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, stepRunResponse{Data: sr})
}

func parseID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid id: must be a UUID")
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

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	if stderrors.Is(err, ErrWorkflowUnavailable) {
		httpserver.WriteError(w, r, http.StatusServiceUnavailable, httpserver.CodeInternal,
			"workflow engine is not configured")
		return
	}
	httpserver.WriteDomainError(w, r, err)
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
