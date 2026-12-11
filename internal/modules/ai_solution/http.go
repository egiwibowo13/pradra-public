package ai_solution

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// MountRoutes registers the AI solution HTTP routes on the given chi router.
// The router is expected to be the /api/v1 group. Routes are registered directly
// (not via r.Route) so ai_capability can safely add /ai-solutions/{solution_id}/capabilities.
func MountRoutes(r chi.Router, svc *Service) {
	h := &handlers{svc: svc}
	r.Post("/ai-solutions", h.create)
	r.Get("/ai-solutions", h.list)
	r.Get("/ai-solutions/{id}", h.get)
	r.Patch("/ai-solutions/{id}", h.update)
	r.Delete("/ai-solutions/{id}", h.delete)
	r.Post("/ai-solutions/{id}/activate", h.activate)
	r.Post("/ai-solutions/{id}/deprecate", h.deprecate)
	r.Post("/ai-solutions/{id}/archive", h.archive)
	r.Post("/ai-solutions/{id}/revive", h.revive)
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

type listResponse struct {
	Data []*Solution `json:"data"`
	Page Page        `json:"page"`
}

type singleResponse struct {
	Data *Solution `json:"data"`
}

type createRequest struct {
	WorkspaceID    string         `json:"workspace_id"`
	Name           string         `json:"name"`
	Description    string         `json:"description,omitempty"`
	BusinessDomain string         `json:"business_domain,omitempty"`
	Metadata       map[string]any `json:"metadata,omitempty"`
	OwnerID        string         `json:"owner_id,omitempty"`
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) {
	var req createRequest
	if err := decodeJSON(r, &req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, err.Error())
		return
	}
	wsID, err := uuid.Parse(req.WorkspaceID)
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid workspace_id: must be a UUID")
		return
	}
	var ownerID *uuid.UUID
	if req.OwnerID != "" {
		oid, err := uuid.Parse(req.OwnerID)
		if err != nil {
			httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
				"invalid owner_id: must be a UUID")
			return
		}
		ownerID = &oid
	}
	sol, err := h.svc.Create(r.Context(), CreateInput{
		WorkspaceID:    wsID,
		Name:           req.Name,
		Description:    req.Description,
		BusinessDomain: req.BusinessDomain,
		Metadata:       req.Metadata,
		OwnerID:        ownerID,
	})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, singleResponse{Data: sol})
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
		Status:      Status(q.Get("status")),
	}
	sols, total, err := h.svc.List(r.Context(), p)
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
		Data: sols,
		Page: Page{Number: p.Page, Size: p.PageSize, TotalPages: pages, TotalItems: total},
	})
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	sol, err := h.svc.Get(r.Context(), id)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, singleResponse{Data: sol})
}

type updateRequest struct {
	Name           *string         `json:"name,omitempty"`
	Description    *string         `json:"description,omitempty"`
	BusinessDomain *string         `json:"business_domain,omitempty"`
	Metadata       *map[string]any `json:"metadata,omitempty"`
	OwnerID        *string         `json:"owner_id,omitempty"`
}

func (h *handlers) update(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	var req updateRequest
	if err := decodeJSON(r, &req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, err.Error())
		return
	}
	in := UpdateInput{
		Name:           req.Name,
		Description:    req.Description,
		BusinessDomain: req.BusinessDomain,
		Metadata:       req.Metadata,
	}
	if req.OwnerID != nil {
		if *req.OwnerID == "" {
			// clear owner
			uid := uuid.Nil
			in.OwnerID = &uid
		} else {
			oid, err := uuid.Parse(*req.OwnerID)
			if err != nil {
				httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
					"invalid owner_id: must be a UUID")
				return
			}
			in.OwnerID = &oid
		}
	}
	sol, err := h.svc.Update(r.Context(), id, in)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, singleResponse{Data: sol})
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

func (h *handlers) activate(w http.ResponseWriter, r *http.Request) {
	h.lifecycle(w, r, h.svc.Activate)
}
func (h *handlers) deprecate(w http.ResponseWriter, r *http.Request) {
	h.lifecycle(w, r, h.svc.Deprecate)
}
func (h *handlers) archive(w http.ResponseWriter, r *http.Request) {
	h.lifecycle(w, r, h.svc.Archive)
}
func (h *handlers) revive(w http.ResponseWriter, r *http.Request) {
	h.lifecycle(w, r, h.svc.Revive)
}

func (h *handlers) lifecycle(
	w http.ResponseWriter,
	r *http.Request,
	fn func(ctx context.Context, id uuid.UUID) (*Solution, error),
) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	sol, err := fn(r.Context(), id)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, singleResponse{Data: sol})
}

func parseID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid id: must be a UUID")
		return uuid.Nil, false
	}
	return id, true
}

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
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
