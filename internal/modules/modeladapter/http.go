package modeladapter

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// MountRoutes registers the model adapter routes. Registered directly (not under
// a shared r.Route block) per §6.3. The org path parameter is named {id} to
// match the organization module's /organizations/{id} routes — chi conflicts if
// the same position carries two different wildcard names. authz may be nil to
// disable RBAC (tests).
//
// Everything is gated on manage:model_adapter, scoped to the org in the path:
// platform_admin (any org) or that org's org_admin.
func MountRoutes(r chi.Router, svc *Service, authz httpserver.Authorizer) {
	h := &handlers{svc: svc}

	orgScope := func(r *http.Request) []uuid.UUID {
		if id, err := uuid.Parse(chi.URLParam(r, "id")); err == nil {
			return []uuid.UUID{id}
		}
		return nil
	}
	guard := func() func(http.Handler) http.Handler {
		return httpserver.RequirePermission(authz, "manage", "model_adapter", orgScope)
	}

	r.With(guard()).Post("/organizations/{id}/model-adapters", h.create)
	r.With(guard()).Get("/organizations/{id}/model-adapters", h.list)
	r.With(guard()).Get("/organizations/{id}/model-adapters/{adapterID}", h.get)
	r.With(guard()).Patch("/organizations/{id}/model-adapters/{adapterID}", h.update)
	r.With(guard()).Delete("/organizations/{id}/model-adapters/{adapterID}", h.delete)

	r.With(guard()).Put("/organizations/{id}/capabilities/{capabilityID}/model-pin", h.pin)
	r.With(guard()).Get("/organizations/{id}/capabilities/{capabilityID}/model-pin", h.getPin)
	r.With(guard()).Delete("/organizations/{id}/capabilities/{capabilityID}/model-pin", h.unpin)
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

type adapterResponse struct {
	Data *ModelAdapter `json:"data"`
}

type adapterListResponse struct {
	Data []*ModelAdapter `json:"data"`
	Page pageMeta        `json:"page"`
}

type pinResponse struct {
	Data *Pin `json:"data"`
}

// adapterRequest is the create/update body. The secret (API key) is write-only:
// accepted here but never echoed back (ModelAdapter has no key field), and on
// update a nil secret keeps the stored one.
type adapterRequest struct {
	Name            string        `json:"name"`
	Description     string        `json:"description,omitempty"`
	Provider        Provider      `json:"provider"`
	ModelIdentifier string        `json:"model_identifier"`
	Config          AdapterConfig `json:"config"`
	Secret          *Credential   `json:"secret,omitempty"`
	// SecretID references a central secret store (P-148) entry; takes
	// priority over Secret when both are present.
	SecretID        *uuid.UUID `json:"secret_id,omitempty"`
	Enabled         *bool      `json:"enabled,omitempty"`
	Deprecated      bool       `json:"deprecated,omitempty"`
	DeprecationNote string     `json:"deprecation_note,omitempty"`
}

func (req adapterRequest) toInput(orgID uuid.UUID) UpsertInput {
	// Enabled defaults to true on create when omitted: registering an adapter to
	// then have to turn it on is friction with no benefit.
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	return UpsertInput{
		OrgID:           orgID,
		Name:            req.Name,
		Description:     req.Description,
		Provider:        req.Provider,
		ModelIdentifier: req.ModelIdentifier,
		Config:          req.Config,
		Secret:          req.Secret,
		SecretID:        req.SecretID,
		Enabled:         enabled,
		Deprecated:      req.Deprecated,
		DeprecationNote: req.DeprecationNote,
	}
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) {
	orgID, ok := parseOrgID(w, r)
	if !ok {
		return
	}
	var req adapterRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return
	}
	in := req.toInput(orgID)
	in.CreatedBy = principalID(r)
	m, err := h.svc.Create(r.Context(), in)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, adapterResponse{Data: m})
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	orgID, ok := parseOrgID(w, r)
	if !ok {
		return
	}
	p := ListParams{OrgID: orgID}
	p.Page, _ = strconv.Atoi(r.URL.Query().Get("page"))
	p.PageSize, _ = strconv.Atoi(r.URL.Query().Get("page_size"))
	ms, total, err := h.svc.List(r.Context(), p)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	p.Normalize()
	writeJSON(w, http.StatusOK, adapterListResponse{
		Data: ms,
		Page: pageMeta{Number: p.Page, Size: p.PageSize, TotalItems: total, TotalPages: totalPages(total, p.PageSize)},
	})
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	m, ok := h.loadScoped(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, adapterResponse{Data: m})
}

func (h *handlers) update(w http.ResponseWriter, r *http.Request) {
	existing, ok := h.loadScoped(w, r)
	if !ok {
		return
	}
	var req adapterRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return
	}
	m, err := h.svc.Update(r.Context(), existing.ID, req.toInput(existing.OrgID), principalID(r))
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, adapterResponse{Data: m})
}

func (h *handlers) delete(w http.ResponseWriter, r *http.Request) {
	m, ok := h.loadScoped(w, r)
	if !ok {
		return
	}
	if err := h.svc.Delete(r.Context(), m.ID); err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// pinRequest binds a capability version to an adapter.
type pinRequest struct {
	AdapterID         uuid.UUID `json:"adapter_id"`
	CapabilityVersion int       `json:"capability_version,omitempty"`
}

func (h *handlers) pin(w http.ResponseWriter, r *http.Request) {
	orgID, ok := parseOrgID(w, r)
	if !ok {
		return
	}
	capID, ok := parseUUID(w, r, "capabilityID", "capability id")
	if !ok {
		return
	}
	var req pinRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return
	}
	p, err := h.svc.Pin(r.Context(), orgID, PinInput{
		CapabilityID:      capID,
		CapabilityVersion: req.CapabilityVersion,
		AdapterID:         req.AdapterID,
		CreatedBy:         principalID(r),
	})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pinResponse{Data: p})
}

func (h *handlers) getPin(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseUUID(w, r, "capabilityID", "capability id")
	if !ok {
		return
	}
	p, err := h.svc.GetPin(r.Context(), capID, pinVersion(r))
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pinResponse{Data: p})
}

func (h *handlers) unpin(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseUUID(w, r, "capabilityID", "capability id")
	if !ok {
		return
	}
	if err := h.svc.Unpin(r.Context(), capID, pinVersion(r)); err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// loadScoped fetches the adapter named in the path and confirms it belongs to
// the org in the path — so a valid org_admin token for org A cannot read or
// mutate org B's adapter by id. A cross-org id is answered not-found, never with
// the other org's row.
func (h *handlers) loadScoped(w http.ResponseWriter, r *http.Request) (*ModelAdapter, bool) {
	orgID, ok := parseOrgID(w, r)
	if !ok {
		return nil, false
	}
	id, ok := parseUUID(w, r, "adapterID", "adapter id")
	if !ok {
		return nil, false
	}
	m, err := h.svc.Get(r.Context(), id)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return nil, false
	}
	if m.OrgID != orgID {
		httpserver.WriteError(w, r, http.StatusNotFound, httpserver.CodeNotFound, "adapter not found")
		return nil, false
	}
	return m, true
}

func pinVersion(r *http.Request) int {
	v, _ := strconv.Atoi(r.URL.Query().Get("capability_version"))
	return v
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
