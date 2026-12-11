package workspace

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// MountRoutes registers the workspace HTTP routes on the given chi router.
// The router is expected to be the /api/v1 group. No permission enforcement —
// use MountRoutesWithAuthz for that.
func MountRoutes(r chi.Router, svc *Service) {
	mountWsRoutes(r, svc, nil)
}

// MountRoutesWithAuthz registers the workspace routes with RBAC enforcement.
// authz may be nil to disable enforcement (used by tests).
func MountRoutesWithAuthz(r chi.Router, svc *Service, authz httpserver.Authorizer) {
	mountWsRoutes(r, svc, authz)
}

func mountWsRoutes(r chi.Router, svc *Service, authz httpserver.Authorizer) {
	h := &handlers{svc: svc}

	// create: organization_id comes from the JSON body.
	createScope := func(r *http.Request) []uuid.UUID {
		if r.Body == nil {
			return nil
		}
		b, err := io.ReadAll(r.Body)
		_ = r.Body.Close()
		r.Body = io.NopCloser(bytes.NewReader(b))
		if err != nil {
			return nil
		}
		var body struct {
			OrganizationID string `json:"organization_id"`
		}
		if json.Unmarshal(b, &body) != nil {
			return nil
		}
		id, err := uuid.Parse(body.OrganizationID)
		if err != nil {
			return nil
		}
		return []uuid.UUID{id}
	}
	// list: organization_id comes from the query string.
	listScope := func(r *http.Request) []uuid.UUID {
		if id, err := uuid.Parse(r.URL.Query().Get("organization_id")); err == nil {
			return []uuid.UUID{id}
		}
		return nil
	}
	// by-id routes: resolve the workspace to get its org id so org-scoped roles
	// (e.g. org_admin) also apply. On lookup failure, fall back to platform-only.
	wsScope := func(r *http.Request) []uuid.UUID {
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return nil
		}
		w, err := svc.Get(r.Context(), id)
		if err != nil {
			return nil
		}
		return []uuid.UUID{id, w.OrganizationID}
	}

	r.Route("/workspaces", func(r chi.Router) {
		r.With(httpserver.RequirePermission(authz, "create", "workspace", createScope)).Post("/", h.create)
		r.With(httpserver.RequirePermission(authz, "read", "workspace", listScope)).Get("/", h.list)
		r.With(httpserver.RequirePermission(authz, "read", "workspace", wsScope)).Get("/{id}", h.get)
		r.With(httpserver.RequirePermission(authz, "update", "workspace", wsScope)).Patch("/{id}", h.update)
		r.With(httpserver.RequirePermission(authz, "delete", "workspace", wsScope)).Delete("/{id}", h.delete)
		r.With(httpserver.RequirePermission(authz, "manage", "workspace", wsScope)).Post("/{id}/archive", h.archive)
		r.With(httpserver.RequirePermission(authz, "manage", "workspace", wsScope)).Post("/{id}/restore", h.restore)
		r.Route("/{id}/members", func(r chi.Router) {
			r.With(httpserver.RequirePermission(authz, "manage_members", "workspace", wsScope)).Post("/", h.addMember)
			r.With(httpserver.RequirePermission(authz, "read", "workspace", wsScope)).Get("/", h.listMembers)
			r.With(httpserver.RequirePermission(authz, "manage_members", "workspace", wsScope)).Delete("/{userID}", h.removeMember)
		})
	})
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
	Data []*Workspace `json:"data"`
	Page Page         `json:"page"`
}

type singleResponse struct {
	Data *Workspace `json:"data"`
}

type memberListResponse struct {
	Data []*Member `json:"data"`
}

type memberResponse struct {
	Data *Member `json:"data"`
}

type createRequest struct {
	OrganizationID string         `json:"organization_id"`
	Name           string         `json:"name"`
	Slug           string         `json:"slug"`
	Config         map[string]any `json:"config,omitempty"`
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) {
	var req createRequest
	if err := decodeJSON(r, &req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, err.Error())
		return
	}
	orgID, err := uuid.Parse(req.OrganizationID)
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid organization_id: must be a UUID")
		return
	}
	ws, err := h.svc.Create(r.Context(), CreateWorkspaceInput{
		OrganizationID: orgID,
		Name:           req.Name,
		Slug:           req.Slug,
		Config:         req.Config,
	})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, singleResponse{Data: ws})
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	orgID, err := uuid.Parse(q.Get("organization_id"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid or missing organization_id query parameter")
		return
	}
	p := ListParams{
		OrganizationID: orgID,
		Page:           atoiOrDefault(q.Get("page"), 1),
		PageSize:       atoiOrDefault(q.Get("page_size"), 20),
		Status:         Status(q.Get("status")),
	}
	wss, total, err := h.svc.List(r.Context(), p)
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
		Data: wss,
		Page: Page{
			Number:     p.Page,
			Size:       p.PageSize,
			TotalPages: pages,
			TotalItems: total,
		},
	})
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "id")
	if !ok {
		return
	}
	ws, err := h.svc.Get(r.Context(), id)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, singleResponse{Data: ws})
}

type updateRequest struct {
	Name   *string         `json:"name,omitempty"`
	Config *map[string]any `json:"config,omitempty"`
}

func (h *handlers) update(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "id")
	if !ok {
		return
	}
	var req updateRequest
	if err := decodeJSON(r, &req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, err.Error())
		return
	}
	ws, err := h.svc.Update(r.Context(), id, UpdateWorkspaceInput{
		Name:   req.Name,
		Config: req.Config,
	})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, singleResponse{Data: ws})
}

func (h *handlers) delete(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "id")
	if !ok {
		return
	}
	if err := h.svc.Delete(r.Context(), id); err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handlers) archive(w http.ResponseWriter, r *http.Request) {
	h.lifecycle(w, r, h.svc.Archive)
}

func (h *handlers) restore(w http.ResponseWriter, r *http.Request) {
	h.lifecycle(w, r, h.svc.Restore)
}

func (h *handlers) lifecycle(
	w http.ResponseWriter,
	r *http.Request,
	fn func(ctx context.Context, id uuid.UUID) (*Workspace, error),
) {
	id, ok := parseID(w, r, "id")
	if !ok {
		return
	}
	ws, err := fn(r.Context(), id)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, singleResponse{Data: ws})
}

// --- Members ----------------------------------------------------------------

type addMemberRequest struct {
	UserID string  `json:"user_id"`
	RoleID *string `json:"role_id,omitempty"`
}

func (h *handlers) addMember(w http.ResponseWriter, r *http.Request) {
	workspaceID, ok := parseID(w, r, "id")
	if !ok {
		return
	}
	var req addMemberRequest
	if err := decodeJSON(r, &req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, err.Error())
		return
	}
	userID, err := uuid.Parse(req.UserID)
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid user_id: must be a UUID")
		return
	}
	var roleID *uuid.UUID
	if req.RoleID != nil && *req.RoleID != "" {
		rid, err := uuid.Parse(*req.RoleID)
		if err != nil {
			httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
				"invalid role_id: must be a UUID")
			return
		}
		roleID = &rid
	}
	m, err := h.svc.AddMember(r.Context(), AddMemberInput{
		WorkspaceID: workspaceID,
		UserID:      userID,
		RoleID:      roleID,
	})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, memberResponse{Data: m})
}

func (h *handlers) listMembers(w http.ResponseWriter, r *http.Request) {
	workspaceID, ok := parseID(w, r, "id")
	if !ok {
		return
	}
	members, err := h.svc.ListMembers(r.Context(), workspaceID)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, memberListResponse{Data: members})
}

func (h *handlers) removeMember(w http.ResponseWriter, r *http.Request) {
	workspaceID, ok := parseID(w, r, "id")
	if !ok {
		return
	}
	userID, ok := parseID(w, r, "userID")
	if !ok {
		return
	}
	if err := h.svc.RemoveMember(r.Context(), workspaceID, userID); err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- helpers ----------------------------------------------------------------

func parseID(w http.ResponseWriter, r *http.Request, param string) (uuid.UUID, bool) {
	raw := chi.URLParam(r, param)
	id, err := uuid.Parse(raw)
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
