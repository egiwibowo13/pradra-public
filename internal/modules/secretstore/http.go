package secretstore

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// MountRoutes registers the secret store routes. Registered directly (not
// under a shared r.Route block) per §6.3. authz may be nil to disable RBAC
// (tests).
//
// Everything is gated on manage:secrets, scoped to the org in the path:
// platform_admin (any org) or that org's org_admin — same shape as
// manage:model_adapter and manage:finetune.
func MountRoutes(r chi.Router, svc *Service, authz httpserver.Authorizer) {
	h := &handlers{svc: svc}

	orgScope := func(r *http.Request) []uuid.UUID {
		if id, err := uuid.Parse(chi.URLParam(r, "id")); err == nil {
			return []uuid.UUID{id}
		}
		return nil
	}
	guard := func() func(http.Handler) http.Handler {
		return httpserver.RequirePermission(authz, "manage", "secrets", orgScope)
	}

	r.With(guard()).Post("/organizations/{id}/secrets", h.create)
	r.With(guard()).Get("/organizations/{id}/secrets", h.list)
	r.With(guard()).Get("/organizations/{id}/secrets/{secretID}", h.get)
	r.With(guard()).Patch("/organizations/{id}/secrets/{secretID}", h.rename)
	r.With(guard()).Post("/organizations/{id}/secrets/{secretID}/rotate", h.rotate)
	r.With(guard()).Delete("/organizations/{id}/secrets/{secretID}", h.delete)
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

type secretResponse struct {
	Data *Secret `json:"data"`
}

type secretListResponse struct {
	Data []*Secret `json:"data"`
	Page pageMeta  `json:"page"`
}

// secretRequest is the create body. Payload is write-only: accepted here but
// never echoed back (Secret has no payload field).
type secretRequest struct {
	Name    string  `json:"name"`
	Type    Type    `json:"type"`
	Payload Payload `json:"payload"`
}

type renameRequest struct {
	Name string `json:"name"`
}

type rotateRequest struct {
	Payload Payload `json:"payload"`
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) {
	orgID, ok := parseOrgID(w, r)
	if !ok {
		return
	}
	var req secretRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return
	}
	s, err := h.svc.Create(r.Context(), CreateInput{
		OrgID:     orgID,
		Name:      req.Name,
		Type:      req.Type,
		Payload:   req.Payload,
		CreatedBy: principalID(r),
	})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, secretResponse{Data: s})
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	orgID, ok := parseOrgID(w, r)
	if !ok {
		return
	}
	p := ListParams{OrgID: orgID, Type: Type(r.URL.Query().Get("type"))}
	p.Page, _ = strconv.Atoi(r.URL.Query().Get("page"))
	p.PageSize, _ = strconv.Atoi(r.URL.Query().Get("page_size"))
	ss, total, err := h.svc.List(r.Context(), p)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	p.Normalize()
	writeJSON(w, http.StatusOK, secretListResponse{
		Data: ss,
		Page: pageMeta{Number: p.Page, Size: p.PageSize, TotalItems: total, TotalPages: totalPages(total, p.PageSize)},
	})
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	s, ok := h.loadScoped(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, secretResponse{Data: s})
}

func (h *handlers) rename(w http.ResponseWriter, r *http.Request) {
	existing, ok := h.loadScoped(w, r)
	if !ok {
		return
	}
	var req renameRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return
	}
	s, err := h.svc.Rename(r.Context(), existing.ID, RenameInput{Name: req.Name, UpdatedBy: principalID(r)})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, secretResponse{Data: s})
}

func (h *handlers) rotate(w http.ResponseWriter, r *http.Request) {
	existing, ok := h.loadScoped(w, r)
	if !ok {
		return
	}
	var req rotateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return
	}
	s, err := h.svc.Rotate(r.Context(), existing.ID, RotateInput{Payload: req.Payload, UpdatedBy: principalID(r)})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, secretResponse{Data: s})
}

func (h *handlers) delete(w http.ResponseWriter, r *http.Request) {
	s, ok := h.loadScoped(w, r)
	if !ok {
		return
	}
	if err := h.svc.Delete(r.Context(), s.ID); err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// loadScoped fetches the secret named in the path and confirms it belongs to
// the org in the path — so a valid org_admin token for org A cannot read or
// mutate org B's secret by id. A cross-org id is answered not-found, never
// with the other org's row.
func (h *handlers) loadScoped(w http.ResponseWriter, r *http.Request) (*Secret, bool) {
	orgID, ok := parseOrgID(w, r)
	if !ok {
		return nil, false
	}
	id, ok := parseUUID(w, r, "secretID", "secret id")
	if !ok {
		return nil, false
	}
	s, err := h.svc.Get(r.Context(), id)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return nil, false
	}
	if s.OrgID != orgID {
		httpserver.WriteError(w, r, http.StatusNotFound, httpserver.CodeNotFound, "secret not found")
		return nil, false
	}
	return s, true
}

func parseOrgID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	return parseUUID(w, r, "id", "organization id")
}

func parseUUID(w http.ResponseWriter, r *http.Request, param, label string) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, param))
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
