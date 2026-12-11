package organization

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// MountRoutes registers the organization HTTP routes on the given chi router.
// The router is expected to be the /api/v1 group. Routes are registered directly
// (not via r.Route) so other modules can safely add routes under /organizations.
func MountRoutes(r chi.Router, svc *Service) {
	mountOrgRoutes(r, svc, nil)
}

// MountRoutesWithAuthz registers the organization routes with RBAC enforcement.
// authz may be nil to disable enforcement (used by tests).
func MountRoutesWithAuthz(r chi.Router, svc *Service, authz httpserver.Authorizer) {
	mountOrgRoutes(r, svc, authz)
}

func mountOrgRoutes(r chi.Router, svc *Service, authz httpserver.Authorizer) {
	h := &handlers{svc: svc}
	orgScope := func(r *http.Request) []uuid.UUID {
		if id, err := uuid.Parse(chi.URLParam(r, "id")); err == nil {
			return []uuid.UUID{id}
		}
		return nil
	}
	r.With(httpserver.RequirePermission(authz, "create", "organization", nil)).Post("/organizations", h.create)
	r.With(httpserver.RequirePermission(authz, "read", "organization", nil)).Get("/organizations", h.list)
	r.Get("/me/organizations", h.myOrganizations)
	r.With(httpserver.RequirePermission(authz, "read", "organization", orgScope)).Get("/organizations/{id}", h.get)
	r.With(httpserver.RequirePermission(authz, "update", "organization", orgScope)).Patch("/organizations/{id}", h.update)
	r.With(httpserver.RequirePermission(authz, "delete", "organization", orgScope)).Delete("/organizations/{id}", h.delete)
	r.With(httpserver.RequirePermission(authz, "manage", "organization", orgScope)).Post("/organizations/{id}/activate", h.activate)
	r.With(httpserver.RequirePermission(authz, "manage", "organization", orgScope)).Post("/organizations/{id}/suspend", h.suspend)
	r.With(httpserver.RequirePermission(authz, "manage", "organization", orgScope)).Post("/organizations/{id}/reactivate", h.reactivate)
}

type handlers struct {
	svc *Service
}

// Page is the pagination envelope returned by list endpoints (docs/22).
type Page struct {
	Number     int `json:"number"`
	Size       int `json:"size"`
	TotalPages int `json:"total_pages"`
	TotalItems int `json:"total_items"`
}

type listResponse struct {
	Data []*Organization `json:"data"`
	Page Page            `json:"page"`
}

type singleResponse struct {
	Data *Organization `json:"data"`
}

// createRequest is the JSON body for POST /organizations.
type createRequest struct {
	Name   string         `json:"name"`
	Slug   string         `json:"slug"`
	Config map[string]any `json:"config,omitempty"`
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) {
	var req createRequest
	if err := decodeJSON(r, &req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, err.Error())
		return
	}
	o, err := h.svc.Create(r.Context(), CreateInput{
		Name:   req.Name,
		Slug:   req.Slug,
		Config: req.Config,
	})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, singleResponse{Data: o})
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	p := ListParams{
		Page:     atoiOrDefault(q.Get("page"), 1),
		PageSize: atoiOrDefault(q.Get("page_size"), 20),
		Status:   Status(q.Get("status")),
	}
	orgs, total, err := h.svc.List(r.Context(), p)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	// Normalize for the response envelope after the service call clamps.
	p.Normalize()
	pages := 0
	if total > 0 {
		pages = (total + p.PageSize - 1) / p.PageSize
	}
	writeJSON(w, http.StatusOK, listResponse{
		Data: orgs,
		Page: Page{
			Number:     p.Page,
			Size:       p.PageSize,
			TotalPages: pages,
			TotalItems: total,
		},
	})
}

// myOrganizations is the self-service listing a standard user (org_admin
// scoped to their own org, P-109) hits instead of list: it never requires the
// platform-wide read:organization permission, since it only ever returns
// organizations the caller already has an organization-scoped role in (or
// everything, for a platform_admin).
func (h *handlers) myOrganizations(w http.ResponseWriter, r *http.Request) {
	p := httpserver.PrincipalFromContext(r.Context())
	if p.UserID == "" {
		httpserver.WriteError(w, r, http.StatusUnauthorized, httpserver.CodeUnauthorized, "not authenticated")
		return
	}
	userID, err := uuid.Parse(p.UserID)
	if err != nil {
		httpserver.WriteError(w, r, http.StatusUnauthorized, httpserver.CodeUnauthorized, "invalid principal")
		return
	}
	q := r.URL.Query()
	params := ListParams{
		Page:     atoiOrDefault(q.Get("page"), 1),
		PageSize: atoiOrDefault(q.Get("page_size"), 20),
		Status:   Status(q.Get("status")),
	}
	orgs, total, err := h.svc.ListMine(r.Context(), userID, params)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	params.Normalize()
	pages := 0
	if total > 0 {
		pages = (total + params.PageSize - 1) / params.PageSize
	}
	writeJSON(w, http.StatusOK, listResponse{
		Data: orgs,
		Page: Page{
			Number:     params.Page,
			Size:       params.PageSize,
			TotalPages: pages,
			TotalItems: total,
		},
	})
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	o, err := h.svc.Get(r.Context(), id)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, singleResponse{Data: o})
}

// updateRequest is the JSON body for PATCH /organizations/{id}. All fields
// optional; nil fields are left untouched.
type updateRequest struct {
	Name   *string         `json:"name,omitempty"`
	Config *map[string]any `json:"config,omitempty"`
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
	o, err := h.svc.Update(r.Context(), id, UpdateInput{
		Name:   req.Name,
		Config: req.Config,
	})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, singleResponse{Data: o})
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

func (h *handlers) suspend(w http.ResponseWriter, r *http.Request) {
	h.lifecycle(w, r, h.svc.Suspend)
}

func (h *handlers) reactivate(w http.ResponseWriter, r *http.Request) {
	h.lifecycle(w, r, h.svc.Reactivate)
}

func (h *handlers) lifecycle(
	w http.ResponseWriter,
	r *http.Request,
	fn func(ctx context.Context, id uuid.UUID) (*Organization, error),
) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	o, err := fn(r.Context(), id)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, singleResponse{Data: o})
}

// parseID extracts and validates the {id} path parameter as a UUID. On failure
// it writes a 400/404 envelope and returns ok=false.
func parseID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	raw := chi.URLParam(r, "id")
	id, err := uuid.Parse(raw)
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid organization id: must be a UUID")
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
