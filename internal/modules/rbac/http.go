package rbac

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// MountRoutes registers the authenticated RBAC management routes (list roles,
// assign a role). The router is expected to be the protected /api/v1 subgroup.
// authz may be nil to disable permission enforcement on the assign endpoint.
func MountRoutes(r chi.Router, svc *Service, authz httpserver.Authorizer) {
	h := &handlers{svc: svc}
	r.Get("/roles", h.listRoles)
	r.Get("/me/permissions", h.myPermission)
	r.With(httpserver.RequirePermission(authz, "admin", "platform", nil)).
		Post("/users/{userID}/roles", h.assignRole)
}

type handlers struct {
	svc *Service
}

func (h *handlers) listRoles(w http.ResponseWriter, r *http.Request) {
	roles, err := h.svc.ListRoles(r.Context())
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listResponse{Data: roles})
}

type assignRoleRequest struct {
	RoleID    string  `json:"role_id"`
	ScopeType string  `json:"scope_type"`
	ScopeID   *string `json:"scope_id,omitempty"`
}

func (h *handlers) assignRole(w http.ResponseWriter, r *http.Request) {
	targetUserID, ok := parseUserID(w, r)
	if !ok {
		return
	}
	var req assignRoleRequest
	if err := decodeJSON(r, &req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, err.Error())
		return
	}
	roleID, err := uuid.Parse(req.RoleID)
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid role_id: must be a UUID")
		return
	}
	var scopeID *uuid.UUID
	if req.ScopeID != nil && *req.ScopeID != "" {
		sid, err := uuid.Parse(*req.ScopeID)
		if err != nil {
			httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
				"invalid scope_id: must be a UUID")
			return
		}
		scopeID = &sid
	}
	if err := h.svc.AssignRole(r.Context(), AssignRoleInput{
		UserID:    targetUserID,
		RoleID:    roleID,
		ScopeType: ScopeType(req.ScopeType),
		ScopeID:   scopeID,
	}); err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type listResponse struct {
	Data []*Role `json:"data"`
}

// myPermission is a self-service pre-flight check: "can I do this?" (P-109
// follow-up). It reuses the same rbac.Service.Check the RequirePermission
// middleware enforces server-side, so the frontend can hide/disable an action
// it knows will be rejected instead of letting the user hit a 403 after
// submitting. It is not a new authorization mechanism — the server-side gate
// on the actual endpoint remains the source of truth.
func (h *handlers) myPermission(w http.ResponseWriter, r *http.Request) {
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
	action := q.Get("action")
	resource := q.Get("resource")
	if action == "" || resource == "" {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"action and resource query parameters are required")
		return
	}
	var scopeIDs []uuid.UUID
	if raw := q.Get("scope_id"); raw != "" {
		sid, err := uuid.Parse(raw)
		if err != nil {
			httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
				"invalid scope_id: must be a UUID")
			return
		}
		scopeIDs = []uuid.UUID{sid}
	}
	allowed, err := h.svc.Check(r.Context(), userID, action, resource, scopeIDs)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, permissionResponse{Allowed: allowed})
}

type permissionResponse struct {
	Allowed bool `json:"allowed"`
}

func parseUserID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "userID"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation,
			"invalid user id: must be a UUID")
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
