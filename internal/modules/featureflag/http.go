package featureflag

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// MountRoutes registers the feature flag routes. Registered directly (not under
// a shared r.Route block) per §6.3 so /organizations can coexist with the
// organization module. authz may be nil to disable RBAC (used by tests).
//
// The org path parameter is named {id} to match the organization module's
// existing /organizations/{id} routes: chi conflicts if the same position is
// registered under two different wildcard names.
func MountRoutes(r chi.Router, svc *Service, authz httpserver.Authorizer) {
	h := &handlers{svc: svc}

	orgScope := func(r *http.Request) []uuid.UUID {
		if id, err := uuid.Parse(chi.URLParam(r, "id")); err == nil {
			return []uuid.UUID{id}
		}
		return nil
	}

	// Catalog management is platform-wide administration (platform_admin only).
	r.With(httpserver.RequirePermission(authz, "admin", "platform", nil)).
		Post("/feature-flags", h.defineFlag)
	r.With(httpserver.RequirePermission(authz, "admin", "platform", nil)).
		Get("/feature-flags", h.listFlags)
	r.With(httpserver.RequirePermission(authz, "admin", "platform", nil)).
		Get("/feature-flags/{key}", h.getFlag)
	r.With(httpserver.RequirePermission(authz, "admin", "platform", nil)).
		Delete("/feature-flags/{key}", h.deleteFlag)

	// Per-org overrides are scoped to the org (platform_admin or that org's
	// org_admin, via manage:feature_flag).
	r.With(httpserver.RequirePermission(authz, "manage", "feature_flag", orgScope)).
		Get("/organizations/{id}/feature-flags", h.listForOrg)
	r.With(httpserver.RequirePermission(authz, "manage", "feature_flag", orgScope)).
		Put("/organizations/{id}/feature-flags/{key}", h.setOverride)
	r.With(httpserver.RequirePermission(authz, "manage", "feature_flag", orgScope)).
		Delete("/organizations/{id}/feature-flags/{key}", h.unsetOverride)
}

type handlers struct {
	svc *Service
}

type flagResponse struct {
	Data *Flag `json:"data"`
}

type flagListResponse struct {
	Data []*Flag `json:"data"`
}

type resolutionResponse struct {
	Data *Resolution `json:"data"`
}

type resolutionListResponse struct {
	Data []Resolution `json:"data"`
}

func (h *handlers) defineFlag(w http.ResponseWriter, r *http.Request) {
	var in DefineInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return
	}
	f, err := h.svc.DefineFlag(r.Context(), in)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, flagResponse{Data: f})
}

func (h *handlers) listFlags(w http.ResponseWriter, r *http.Request) {
	fs, err := h.svc.ListFlags(r.Context())
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, flagListResponse{Data: fs})
}

func (h *handlers) getFlag(w http.ResponseWriter, r *http.Request) {
	f, err := h.svc.GetFlag(r.Context(), chi.URLParam(r, "key"))
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, flagResponse{Data: f})
}

func (h *handlers) deleteFlag(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.DeleteFlag(r.Context(), chi.URLParam(r, "key")); err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handlers) listForOrg(w http.ResponseWriter, r *http.Request) {
	orgID, ok := parseOrgID(w, r)
	if !ok {
		return
	}
	res, err := h.svc.ListForOrg(r.Context(), orgID)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resolutionListResponse{Data: res})
}

// overrideRequest is the set-override body: a single JSON value validated
// against the flag's type.
type overrideRequest struct {
	Value json.RawMessage `json:"value"`
}

func (h *handlers) setOverride(w http.ResponseWriter, r *http.Request) {
	orgID, ok := parseOrgID(w, r)
	if !ok {
		return
	}
	var req overrideRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return
	}
	res, err := h.svc.SetOverride(r.Context(), orgID, chi.URLParam(r, "key"), req.Value, principalID(r))
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resolutionResponse{Data: res})
}

func (h *handlers) unsetOverride(w http.ResponseWriter, r *http.Request) {
	orgID, ok := parseOrgID(w, r)
	if !ok {
		return
	}
	if err := h.svc.UnsetOverride(r.Context(), orgID, chi.URLParam(r, "key")); err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func parseOrgID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid organization id: must be a UUID")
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
