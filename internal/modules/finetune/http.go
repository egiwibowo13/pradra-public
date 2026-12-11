package finetune

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// MountRoutes registers the fine-tuning routes (P-144). Registered directly (not
// under a shared r.Route block) per §6.3, with the org path parameter named {id}
// to match the organization module. authz may be nil to disable RBAC (tests).
//
// Everything is gated on manage:finetune, scoped to the org in the path.
func MountRoutes(r chi.Router, svc *Service, authz httpserver.Authorizer) {
	h := &handlers{svc: svc}

	orgScope := func(r *http.Request) []uuid.UUID {
		if id, err := uuid.Parse(chi.URLParam(r, "id")); err == nil {
			return []uuid.UUID{id}
		}
		return nil
	}
	guard := func() func(http.Handler) http.Handler {
		return httpserver.RequirePermission(authz, "manage", "finetune", orgScope)
	}

	r.With(guard()).Post("/organizations/{id}/finetune/consents", h.grantConsent)
	r.With(guard()).Get("/organizations/{id}/finetune/consents", h.listConsents)
	r.With(guard()).Delete("/organizations/{id}/finetune/consents/{provider}", h.revokeConsent)

	r.With(guard()).Post("/organizations/{id}/finetune/jobs", h.submit)
	r.With(guard()).Get("/organizations/{id}/finetune/jobs", h.listJobs)
	r.With(guard()).Get("/organizations/{id}/finetune/jobs/{jobID}", h.getJob)
}

type handlers struct {
	svc *Service
}

type pageMeta struct {
	Number     int `json:"number"`
	Size       int `json:"size"`
	TotalPages int `json:"total_pages"`
	TotalItems int `json:"total_items"`
}

type consentResponse struct {
	Data *Consent `json:"data"`
}

type consentListResponse struct {
	Data []*Consent `json:"data"`
}

type jobResponse struct {
	Data *Job `json:"data"`
}

type jobListResponse struct {
	Data []*Job   `json:"data"`
	Page pageMeta `json:"page"`
}

// ── consents ─────────────────────────────────────────────────────────────────

type grantConsentRequest struct {
	Provider string `json:"provider"`
	Note     string `json:"note,omitempty"`
}

func (h *handlers) grantConsent(w http.ResponseWriter, r *http.Request) {
	orgID, ok := pathUUID(w, r, "id")
	if !ok {
		return
	}
	var req grantConsentRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return
	}
	c, err := h.svc.GrantConsent(r.Context(), orgID, req.Provider, req.Note, principalID(r))
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, consentResponse{Data: c})
}

func (h *handlers) listConsents(w http.ResponseWriter, r *http.Request) {
	orgID, ok := pathUUID(w, r, "id")
	if !ok {
		return
	}
	cs, err := h.svc.ListConsents(r.Context(), orgID)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, consentListResponse{Data: cs})
}

func (h *handlers) revokeConsent(w http.ResponseWriter, r *http.Request) {
	orgID, ok := pathUUID(w, r, "id")
	if !ok {
		return
	}
	provider := chi.URLParam(r, "provider")
	if err := h.svc.RevokeConsent(r.Context(), orgID, provider); err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ── jobs ─────────────────────────────────────────────────────────────────────

type submitRequest struct {
	WorkspaceID         string         `json:"workspace_id"`
	CapabilityID        string         `json:"capability_id"`
	Path                string         `json:"path"`
	Provider            string         `json:"provider,omitempty"`
	BaseModelIdentifier string         `json:"base_model_identifier"`
	DatasetVersionID    string         `json:"dataset_version_id"`
	Hyperparams         map[string]any `json:"hyperparams,omitempty"`
}

func (h *handlers) submit(w http.ResponseWriter, r *http.Request) {
	orgID, ok := pathUUID(w, r, "id")
	if !ok {
		return
	}
	var req submitRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return
	}
	wsID, ok := parseUUIDField(w, r, req.WorkspaceID, "workspace_id")
	if !ok {
		return
	}
	capID, ok := parseUUIDField(w, r, req.CapabilityID, "capability_id")
	if !ok {
		return
	}
	dsvID, ok := parseUUIDField(w, r, req.DatasetVersionID, "dataset_version_id")
	if !ok {
		return
	}
	job, err := h.svc.Submit(r.Context(), SubmitInput{
		OrgID:               orgID,
		WorkspaceID:         wsID,
		CapabilityID:        capID,
		Path:                Path(req.Path),
		Provider:            req.Provider,
		BaseModelIdentifier: req.BaseModelIdentifier,
		DatasetVersionID:    dsvID,
		Hyperparams:         req.Hyperparams,
		CreatedBy:           principalID(r),
	})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	// A fine-tune runs asynchronously: 202 + the job to poll, per §6.4.
	writeJSON(w, http.StatusAccepted, jobResponse{Data: job})
}

func (h *handlers) getJob(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "jobID")
	if !ok {
		return
	}
	job, err := h.svc.Get(r.Context(), id)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, jobResponse{Data: job})
}

func (h *handlers) listJobs(w http.ResponseWriter, r *http.Request) {
	capID, err := uuid.Parse(r.URL.Query().Get("capability_id"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"capability_id query parameter is required and must be a UUID")
		return
	}
	p := ListParams{
		CapabilityID: capID,
		Page:         atoiOr(r.URL.Query().Get("page"), 1),
		PageSize:     atoiOr(r.URL.Query().Get("page_size"), 20),
		Status:       Status(r.URL.Query().Get("status")),
	}
	jobs, total, err := h.svc.List(r.Context(), p)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	p.Normalize()
	writeJSON(w, http.StatusOK, jobListResponse{
		Data: jobs,
		Page: pageMeta{
			Number:     p.Page,
			Size:       p.PageSize,
			TotalPages: totalPages(total, p.PageSize),
			TotalItems: total,
		},
	})
}

// ── helpers ──────────────────────────────────────────────────────────────────

func pathUUID(w http.ResponseWriter, r *http.Request, param string) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, param))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid "+param+": must be a UUID")
		return uuid.UUID{}, false
	}
	return id, true
}

func parseUUIDField(w http.ResponseWriter, r *http.Request, raw, field string) (uuid.UUID, bool) {
	id, err := uuid.Parse(raw)
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid "+field+": must be a UUID")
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

func atoiOr(s string, def int) int {
	if s == "" {
		return def
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return n
}

func totalPages(total, size int) int {
	if size <= 0 {
		return 0
	}
	return (total + size - 1) / size
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
