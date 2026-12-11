package model_registry

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	"github.com/aiforge/aiforge/internal/modules/capability_binding"
	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// MountRoutes registers the model registry HTTP routes on the given chi router.
func MountRoutes(r chi.Router, svc *Service) {
	h := &handlers{svc: svc}
	r.Post("/models", h.register)
	r.Get("/models", h.list)
	r.Get("/models/{id}", h.get)
	r.Get("/models/{id}/lineage", h.lineage)
	r.Get("/models/{id}/promotions", h.promotions)
	r.Post("/models/{id}/publish", h.publish)
	r.Post("/models/{id}/activate", h.activate)
	r.Post("/models/{id}/rollback", h.rollback)
	r.Post("/models/{id}/acceptance-check", h.acceptanceCheck)
}

type handlers struct {
	svc *Service
}

type registerRequest struct {
	WorkspaceID  uuid.UUID `json:"workspace_id"`
	Name         string    `json:"name"`
	ExperimentID uuid.UUID `json:"experiment_id"`
}

type Page struct {
	Number     int `json:"number"`
	Size       int `json:"size"`
	TotalPages int `json:"total_pages"`
	TotalItems int `json:"total_items"`
}

type listResponse struct {
	Data []*Model `json:"data"`
	Page Page     `json:"page"`
}

type singleResponse struct {
	Data *Model `json:"data"`
}

type lineageResponse struct {
	Data *Lineage `json:"data"`
}

func (h *handlers) register(w http.ResponseWriter, r *http.Request) {
	var req registerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return
	}
	m, err := h.svc.RegisterCandidate(r.Context(), RegisterCandidateInput{
		WorkspaceID:  req.WorkspaceID,
		Name:         req.Name,
		ExperimentID: req.ExperimentID,
	})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, singleResponse{Data: m})
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	wsID, err := uuid.Parse(q.Get("workspace_id"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid or missing workspace_id query parameter")
		return
	}
	p := ListParams{
		WorkspaceID: wsID,
		Page:        atoiOrDefault(q.Get("page"), 1),
		PageSize:    atoiOrDefault(q.Get("page_size"), 20),
		Name:        q.Get("name"),
		Stage:       Stage(q.Get("stage")),
		Algorithm:   q.Get("algorithm"),
	}
	models, total, err := h.svc.List(r.Context(), p)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	p.Normalize()
	pages := 0
	if total > 0 {
		pages = (total + p.PageSize - 1) / p.PageSize
	}
	writeJSON(w, http.StatusOK, listResponse{
		Data: models,
		Page: Page{Number: p.Page, Size: p.PageSize, TotalPages: pages, TotalItems: total},
	})
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid id: must be a UUID")
		return
	}
	m, err := h.svc.Get(r.Context(), id)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, singleResponse{Data: m})
}

func (h *handlers) lineage(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid id: must be a UUID")
		return
	}
	l, err := h.svc.Lineage(r.Context(), id)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, lineageResponse{Data: l})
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

type capabilityRequest struct {
	CapabilityID uuid.UUID `json:"capability_id"`
}

type optionalCapabilityRequest struct {
	CapabilityID *uuid.UUID `json:"capability_id,omitempty"`
}

type publishResponse struct {
	Data *PublishResult `json:"data"`
}

type bindingResponse struct {
	Data *capability_binding.Binding `json:"data"`
}

type promotionsResponse struct {
	Data []*Promotion `json:"data"`
}

type acceptanceCheckResponse struct {
	Data *ai_capability.AcceptanceCheck `json:"data"`
}

func parseID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid id: must be a UUID")
		return uuid.UUID{}, false
	}
	return id, true
}

func (h *handlers) publish(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	var req optionalCapabilityRequest
	if r.Body != nil && r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
			return
		}
	}
	result, err := h.svc.Publish(r.Context(), id, req.CapabilityID, nil)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, publishResponse{Data: result})
}

func (h *handlers) activate(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	var req capabilityRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.CapabilityID == (uuid.UUID{}) {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"capability_id is required")
		return
	}
	binding, err := h.svc.Activate(r.Context(), id, req.CapabilityID, nil)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, bindingResponse{Data: binding})
}

func (h *handlers) rollback(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	var req capabilityRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.CapabilityID == (uuid.UUID{}) {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"capability_id is required")
		return
	}
	binding, err := h.svc.Rollback(r.Context(), id, req.CapabilityID, nil)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, bindingResponse{Data: binding})
}

func (h *handlers) promotions(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	promos, err := h.svc.Promotions(r.Context(), id)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	if promos == nil {
		promos = []*Promotion{}
	}
	writeJSON(w, http.StatusOK, promotionsResponse{Data: promos})
}

func (h *handlers) acceptanceCheck(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	var req capabilityRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.CapabilityID == (uuid.UUID{}) {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"capability_id is required")
		return
	}
	check, err := h.svc.AcceptanceCheck(r.Context(), id, req.CapabilityID)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, acceptanceCheckResponse{Data: check})
}
