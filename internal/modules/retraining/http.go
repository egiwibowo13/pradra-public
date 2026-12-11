package retraining

import (
	"encoding/json"
	stderrors "errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// MountRoutes registers the retraining routes. Registered directly rather than
// under a shared r.Route("/capabilities") block: chi panics when two modules
// mount the same prefix, and ai_capability/capability_binding already own it
// (§6.3).
func MountRoutes(r chi.Router, svc *Service) {
	h := &handlers{svc: svc}
	r.Get("/capabilities/{id}/retraining-policy", h.getPolicy)
	r.Put("/capabilities/{id}/retraining-policy", h.putPolicy)
	r.Delete("/capabilities/{id}/retraining-policy", h.deletePolicy)

	r.Post("/capabilities/{id}/retraining-runs", h.trigger)
	r.Get("/capabilities/{id}/retraining-runs", h.listRuns)

	r.Get("/retraining-runs/{id}", h.getRun)
	r.Post("/retraining-runs/{id}/approve", h.approve)
	r.Post("/retraining-runs/{id}/reject", h.reject)
}

type handlers struct {
	svc *Service
}

type policyResponse struct {
	Data *Policy `json:"data"`
}

type runResponse struct {
	Data *Run `json:"data"`
}

type runListResponse struct {
	Data []*Run   `json:"data"`
	Page pageMeta `json:"page"`
}

// pageMeta mirrors the deployment module's Page envelope so retraining runs
// paginate like every other list in the API (docs/22).
type pageMeta struct {
	Number     int `json:"number"`
	Size       int `json:"size"`
	TotalPages int `json:"total_pages"`
	TotalItems int `json:"total_items"`
}

type policyRequest struct {
	WorkspaceID             uuid.UUID `json:"workspace_id"`
	Enabled                 bool      `json:"enabled"`
	ScheduleEnabled         bool      `json:"schedule_enabled"`
	ScheduleIntervalSeconds *int64    `json:"schedule_interval_seconds,omitempty"`
	DriftEnabled            bool      `json:"drift_enabled"`
	DriftThreshold          float64   `json:"drift_threshold,omitempty"`
	MinIntervalSeconds      int64     `json:"min_interval_seconds,omitempty"`
	MaxAutoPromotions       *int      `json:"max_auto_promotions,omitempty"`
	ApprovalMode            string    `json:"approval_mode,omitempty"`
}

type triggerRequest struct {
	// Force skips the cooldown. Deliberately only honoured for the manual
	// trigger this endpoint issues.
	Force bool `json:"force,omitempty"`
}

type rejectRequest struct {
	Reason string `json:"reason,omitempty"`
}

func (h *handlers) getPolicy(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	p, err := h.svc.GetPolicy(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, policyResponse{Data: p})
}

func (h *handlers) putPolicy(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	var req policyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return
	}
	// MaxAutoPromotions passes through as a pointer: an explicit 0 means "never
	// auto-promote" and must survive Normalize, which reads a plain 0 as unset.
	// A zero budget needs no special case downstream — the gate parks the
	// candidate for an owner because used(0) >= max(0).
	in := UpsertPolicyInput{
		WorkspaceID:             req.WorkspaceID,
		CapabilityID:            id,
		Enabled:                 req.Enabled,
		ScheduleEnabled:         req.ScheduleEnabled,
		ScheduleIntervalSeconds: req.ScheduleIntervalSeconds,
		DriftEnabled:            req.DriftEnabled,
		DriftThreshold:          req.DriftThreshold,
		MinIntervalSeconds:      req.MinIntervalSeconds,
		MaxAutoPromotions:       req.MaxAutoPromotions,
		ApprovalMode:            ApprovalMode(req.ApprovalMode),
		UpdatedBy:               principalID(r),
	}
	p, err := h.svc.UpsertPolicy(r.Context(), in)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, policyResponse{Data: p})
}

func (h *handlers) deletePolicy(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	if err := h.svc.DeletePolicy(r.Context(), id); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// trigger starts a manual retraining run. It answers 202 with the run: the
// pipeline runs in the background and the caller polls the run for progress
// (docs/22: long-running operations return 202 + a status resource).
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
		CapabilityID: id,
		Trigger:      TriggerManual,
		CreatedBy:    principalID(r),
		Force:        req.Force,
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
	p := RunListParams{CapabilityID: id, Status: Status(r.URL.Query().Get("status"))}
	if p.Status != "" && !p.Status.Valid() {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid status filter")
		return
	}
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
		Page: pageMeta{
			Number: p.Page, Size: p.PageSize, TotalItems: total,
			TotalPages: totalPages(total, p.PageSize),
		},
	})
}

func (h *handlers) getRun(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	run, err := h.svc.Get(r.Context(), id)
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
	run, err := h.svc.Approve(r.Context(), id, principalID(r))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, runResponse{Data: run})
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
	run, err := h.svc.Reject(r.Context(), id, req.Reason, principalID(r))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, runResponse{Data: run})
}

func parseID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid id: must be a UUID")
		return uuid.UUID{}, false
	}
	return id, true
}

// principalID returns the authenticated user id, or nil when the principal is
// absent or its subject is not a user id (an API token). A nil created_by is
// stored as NULL, which is what distinguishes an automatic promotion from one a
// human approved.
func principalID(r *http.Request) *uuid.UUID {
	p := httpserver.PrincipalFromContext(r.Context())
	id, err := uuid.Parse(p.UserID)
	if err != nil {
		return nil
	}
	return &id
}

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	if stderrors.Is(err, ErrRetrainingUnavailable) {
		httpserver.WriteError(w, r, http.StatusServiceUnavailable, httpserver.CodeInternal,
			"retraining is not configured")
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
