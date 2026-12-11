package plugin

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// MountRoutes registers the plugin routes (P-122). Registered directly (not
// under a shared r.Route block) per §6.3. authz may be nil to disable RBAC
// (tests).
//
// The registry is org-scoped: everything under /organizations/{id}/plugins is
// gated on manage:plugin with the org path id as scope (org_admin manages its
// own plugins). Certification is the one cross-tenant action — gated on
// certify:plugin with a nil scope resolver (platform_admin only), the same
// shape as create:organization.
func MountRoutes(r chi.Router, svc *Service, authz httpserver.Authorizer) {
	h := &handlers{svc: svc}

	orgScope := func(r *http.Request) []uuid.UUID {
		if id, err := uuid.Parse(chi.URLParam(r, "id")); err == nil {
			return []uuid.UUID{id}
		}
		return nil
	}
	manage := func() func(http.Handler) http.Handler {
		return httpserver.RequirePermission(authz, "manage", "plugin", orgScope)
	}
	certify := func() func(http.Handler) http.Handler {
		return httpserver.RequirePermission(authz, "certify", "plugin", nil)
	}

	r.With(manage()).Post("/organizations/{id}/plugins", h.register)
	r.With(manage()).Get("/organizations/{id}/plugins", h.list)
	r.With(manage()).Get("/organizations/{id}/plugins/{pluginID}", h.get)
	r.With(manage()).Delete("/organizations/{id}/plugins/{pluginID}", h.delete)
	r.With(manage()).Patch("/organizations/{id}/plugins/{pluginID}/status", h.setStatus)

	r.With(manage()).Post("/organizations/{id}/plugins/{pluginID}/versions", h.addVersion)
	r.With(manage()).Post("/organizations/{id}/plugins/{pluginID}/versions/{versionID}/validate", h.validate)
	r.With(manage()).Post("/organizations/{id}/plugins/{pluginID}/versions/{versionID}/enable", h.enable)

	r.With(manage()).Get("/organizations/{id}/plugins/{pluginID}/grants", h.listGrants)
	r.With(manage()).Post("/organizations/{id}/plugins/{pluginID}/grants", h.grant)
	r.With(manage()).Delete("/organizations/{id}/plugins/{pluginID}/grants/{workspaceID}", h.revoke)

	r.With(certify()).Put("/organizations/{id}/plugins/{pluginID}/certify", h.certify)
}

type handlers struct{ svc *Service }

// requirePlugin loads the plugin and confirms it belongs to the org in the path
// — the RBAC scope authorizes the org, this closes the gap where a valid
// pluginID from ANOTHER org could be reached under an org the caller does
// administer. A mismatch answers not-found (never leaks the other org's row).
func (h *handlers) requirePlugin(w http.ResponseWriter, r *http.Request) (*Plugin, bool) {
	orgID, ok := pathUUID(w, r, "id")
	if !ok {
		return nil, false
	}
	pluginID, ok := pathUUID(w, r, "pluginID")
	if !ok {
		return nil, false
	}
	p, err := h.svc.Get(r.Context(), pluginID)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return nil, false
	}
	if p.OrgID != orgID {
		httpserver.WriteError(w, r, http.StatusNotFound, httpserver.CodeNotFound, "plugin not found")
		return nil, false
	}
	return p, true
}

type pluginResponse struct {
	Data *Plugin `json:"data"`
}
type pluginListResponse struct {
	Data []*Plugin `json:"data"`
}
type versionResponse struct {
	Data *Version `json:"data"`
}
type grantListResponse struct {
	Data []*Grant `json:"data"`
}
type grantResponse struct {
	Data *Grant `json:"data"`
}

type registerRequest struct {
	Type        string `json:"type"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

func (h *handlers) register(w http.ResponseWriter, r *http.Request) {
	orgID, ok := pathUUID(w, r, "id")
	if !ok {
		return
	}
	var req registerRequest
	if !decode(w, r, &req) {
		return
	}
	p, err := h.svc.Register(r.Context(), RegisterInput{
		OrgID:       orgID,
		Type:        Type(req.Type),
		Name:        req.Name,
		Description: req.Description,
		ActorID:     principalID(r),
	})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, pluginResponse{Data: p})
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	orgID, ok := pathUUID(w, r, "id")
	if !ok {
		return
	}
	ps, err := h.svc.List(r.Context(), orgID, Type(r.URL.Query().Get("type")))
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pluginListResponse{Data: ps})
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	p, ok := h.requirePlugin(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, pluginResponse{Data: p})
}

func (h *handlers) delete(w http.ResponseWriter, r *http.Request) {
	p, ok := h.requirePlugin(w, r)
	if !ok {
		return
	}
	if err := h.svc.Delete(r.Context(), p.ID); err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type setStatusRequest struct {
	Status string `json:"status"`
}

func (h *handlers) setStatus(w http.ResponseWriter, r *http.Request) {
	p, ok := h.requirePlugin(w, r)
	if !ok {
		return
	}
	var req setStatusRequest
	if !decode(w, r, &req) {
		return
	}
	out, err := h.svc.SetPluginStatus(r.Context(), p.ID, Status(req.Status), principalID(r))
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pluginResponse{Data: out})
}

type addVersionRequest struct {
	ImageRef         string   `json:"image_ref"`
	ImageDigest      string   `json:"image_digest"`
	InterfaceVersion string   `json:"interface_version"`
	Manifest         Manifest `json:"manifest"`
}

func (h *handlers) addVersion(w http.ResponseWriter, r *http.Request) {
	p, ok := h.requirePlugin(w, r)
	if !ok {
		return
	}
	var req addVersionRequest
	if !decode(w, r, &req) {
		return
	}
	v, err := h.svc.AddVersion(r.Context(), AddVersionInput{
		PluginID:         p.ID,
		ImageRef:         req.ImageRef,
		ImageDigest:      req.ImageDigest,
		Manifest:         req.Manifest,
		InterfaceVersion: req.InterfaceVersion,
		ActorID:          principalID(r),
	})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, versionResponse{Data: v})
}

// requireVersion loads a version and confirms it belongs to the path plugin
// (which requirePlugin already scoped to the org).
func (h *handlers) requireVersion(w http.ResponseWriter, r *http.Request) (*Version, bool) {
	p, ok := h.requirePlugin(w, r)
	if !ok {
		return nil, false
	}
	vid, ok := pathUUID(w, r, "versionID")
	if !ok {
		return nil, false
	}
	v, err := h.svc.GetVersion(r.Context(), vid)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return nil, false
	}
	if v.PluginID != p.ID {
		httpserver.WriteError(w, r, http.StatusNotFound, httpserver.CodeNotFound, "plugin version not found")
		return nil, false
	}
	return v, true
}

func (h *handlers) validate(w http.ResponseWriter, r *http.Request) {
	v, ok := h.requireVersion(w, r)
	if !ok {
		return
	}
	out, err := h.svc.Validate(r.Context(), v.ID)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, versionResponse{Data: out})
}

func (h *handlers) enable(w http.ResponseWriter, r *http.Request) {
	v, ok := h.requireVersion(w, r)
	if !ok {
		return
	}
	out, err := h.svc.Enable(r.Context(), v.ID)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, versionResponse{Data: out})
}

func (h *handlers) listGrants(w http.ResponseWriter, r *http.Request) {
	p, ok := h.requirePlugin(w, r)
	if !ok {
		return
	}
	gs, err := h.svc.ListGrants(r.Context(), p.ID)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, grantListResponse{Data: gs})
}

type grantRequest struct {
	WorkspaceID string `json:"workspace_id"`
}

func (h *handlers) grant(w http.ResponseWriter, r *http.Request) {
	p, ok := h.requirePlugin(w, r)
	if !ok {
		return
	}
	var req grantRequest
	if !decode(w, r, &req) {
		return
	}
	wsID, err := uuid.Parse(req.WorkspaceID)
	if err != nil {
		httpserver.WriteError(w, r, http.StatusUnprocessableEntity, httpserver.CodeValidation, "workspace_id must be a UUID")
		return
	}
	g, err := h.svc.Grant(r.Context(), p.ID, wsID, principalID(r))
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, grantResponse{Data: g})
}

func (h *handlers) revoke(w http.ResponseWriter, r *http.Request) {
	p, ok := h.requirePlugin(w, r)
	if !ok {
		return
	}
	wsID, ok := pathUUID(w, r, "workspaceID")
	if !ok {
		return
	}
	if err := h.svc.Revoke(r.Context(), p.ID, wsID); err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type certifyRequest struct {
	Certified bool `json:"certified"`
}

func (h *handlers) certify(w http.ResponseWriter, r *http.Request) {
	// Certification is platform-scoped, but the route still lives under an org
	// path for a stable URL — load by pluginID directly (no org match: a
	// platform admin certifies any org's plugin).
	pluginID, ok := pathUUID(w, r, "pluginID")
	if !ok {
		return
	}
	var req certifyRequest
	if !decode(w, r, &req) {
		return
	}
	p, err := h.svc.Certify(r.Context(), pluginID, req.Certified, principalID(r))
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pluginResponse{Data: p})
}

// ── helpers ─────────────────────────────────────────────────────────────────

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return false
	}
	return true
}

func pathUUID(w http.ResponseWriter, r *http.Request, param string) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, param))
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid "+param+": must be a UUID")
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
