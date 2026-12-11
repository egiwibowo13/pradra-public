package agenttool

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// MountRoutes registers the tool registry + allowlist routes. Registry CRUD
// and grant changes are gated on manage:agent_tool (org scope); the grant
// listing on a capability is an open read like the other capability sub-reads.
// Direct registration per §6.3 — /organizations and /capabilities prefixes are
// shared with other modules.
func MountRoutes(r chi.Router, svc *Service, authz httpserver.Authorizer) {
	h := &handlers{svc: svc}

	orgScope := func(req *http.Request) []uuid.UUID {
		id, err := uuid.Parse(chi.URLParam(req, "id"))
		if err != nil {
			return nil // fail secure: platform scope only
		}
		return []uuid.UUID{id}
	}
	// A capability route's org scope is resolved through the capability.
	capScope := func(req *http.Request) []uuid.UUID {
		capID, err := uuid.Parse(chi.URLParam(req, "id"))
		if err != nil {
			return nil
		}
		if svc.orgs == nil {
			return nil
		}
		orgID, err := svc.orgs.OrgOfCapability(req.Context(), capID)
		if err != nil {
			return nil
		}
		return []uuid.UUID{orgID}
	}
	manage := httpserver.RequirePermission(authz, "manage", "agent_tool", orgScope)
	manageCap := httpserver.RequirePermission(authz, "manage", "agent_tool", capScope)

	r.With(manage).Post("/organizations/{id}/agent-tools", h.create)
	r.With(manage).Get("/organizations/{id}/agent-tools", h.list)
	r.With(manage).Get("/organizations/{id}/agent-tools/{toolID}", h.get)
	r.With(manage).Put("/organizations/{id}/agent-tools/{toolID}", h.update)
	r.With(manage).Delete("/organizations/{id}/agent-tools/{toolID}", h.delete)

	// App-context descriptors (P-206). Gated the same way the registry is:
	// a descriptor pins tools and names a prefetch, so editing one is editing
	// how an agent is offered its tools.
	r.With(manage).Get("/organizations/{id}/app-contexts", h.listDescriptors)
	r.With(manage).Put("/organizations/{id}/app-contexts", h.upsertDescriptor)
	r.With(manage).Delete("/organizations/{id}/app-contexts/{contextType}", h.deleteDescriptor)

	r.Get("/capabilities/{id}/agent-tools", h.listGrants)
	r.With(manageCap).Post("/capabilities/{id}/agent-tools/{toolID}", h.grant)
	r.With(manageCap).Delete("/capabilities/{id}/agent-tools/{toolID}", h.revoke)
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

type toolResponse struct {
	Data *Tool `json:"data"`
}

type toolListResponse struct {
	Data []*Tool  `json:"data"`
	Page pageMeta `json:"page"`
}

type grantResponse struct {
	Data *Grant `json:"data"`
}

type grantListResponse struct {
	Data []*Grant `json:"data"`
}

type toolRequest struct {
	Name         string         `json:"name"`
	Description  string         `json:"description,omitempty"`
	InputSchema  map[string]any `json:"input_schema,omitempty"`
	OutputSchema map[string]any `json:"output_schema,omitempty"`
	SideEffect   SideEffect     `json:"side_effect_class"`
	CostWeight   *float64       `json:"cost_weight,omitempty"`
	Permission   string         `json:"permission,omitempty"`
	Backing      Backing        `json:"backing"`
	BackingRef   map[string]any `json:"backing_ref,omitempty"`
	Status       Status         `json:"status,omitempty"`
	// Routing is the optional P-206 selection metadata.
	Routing Routing `json:"routing,omitempty"`
}

func (req toolRequest) input(orgID uuid.UUID, actor *uuid.UUID) UpsertInput {
	in := UpsertInput{
		OrgID:        orgID,
		Name:         req.Name,
		Description:  req.Description,
		InputSchema:  req.InputSchema,
		OutputSchema: req.OutputSchema,
		SideEffect:   req.SideEffect,
		CostWeight:   1,
		Permission:   req.Permission,
		Backing:      req.Backing,
		BackingRef:   req.BackingRef,
		Status:       req.Status,
		Routing:      req.Routing,
		ActorID:      actor,
	}
	if req.CostWeight != nil {
		in.CostWeight = *req.CostWeight
	}
	return in
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) {
	orgID, ok := parseParam(w, r, "id", "organization id")
	if !ok {
		return
	}
	var req toolRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return
	}
	t, err := h.svc.Create(r.Context(), req.input(orgID, principalID(r)))
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toolResponse{Data: t})
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	orgID, ok := parseParam(w, r, "id", "organization id")
	if !ok {
		return
	}
	p := ListParams{OrgID: orgID}
	p.Page, _ = strconv.Atoi(r.URL.Query().Get("page"))
	p.PageSize, _ = strconv.Atoi(r.URL.Query().Get("page_size"))
	tools, total, err := h.svc.List(r.Context(), p)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	p.Normalize()
	writeJSON(w, http.StatusOK, toolListResponse{
		Data: tools,
		Page: pageMeta{Number: p.Page, Size: p.PageSize, TotalItems: total, TotalPages: totalPages(total, p.PageSize)},
	})
}

// inOrg loads the tool and confirms it belongs to the org in the path; a
// cross-org id answers not-found, never the other org's row.
func (h *handlers) inOrg(w http.ResponseWriter, r *http.Request) (*Tool, uuid.UUID, bool) {
	orgID, ok := parseParam(w, r, "id", "organization id")
	if !ok {
		return nil, uuid.UUID{}, false
	}
	toolID, ok := parseParam(w, r, "toolID", "tool id")
	if !ok {
		return nil, uuid.UUID{}, false
	}
	t, err := h.svc.Get(r.Context(), toolID)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return nil, uuid.UUID{}, false
	}
	if t.OrgID != orgID {
		httpserver.WriteDomainError(w, r, domerr.New(domerr.CodeNotFound, "agent tool not found"))
		return nil, uuid.UUID{}, false
	}
	return t, orgID, true
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	t, _, ok := h.inOrg(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, toolResponse{Data: t})
}

func (h *handlers) update(w http.ResponseWriter, r *http.Request) {
	t, orgID, ok := h.inOrg(w, r)
	if !ok {
		return
	}
	var req toolRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return
	}
	updated, err := h.svc.Update(r.Context(), t.ID, req.input(orgID, principalID(r)))
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toolResponse{Data: updated})
}

func (h *handlers) delete(w http.ResponseWriter, r *http.Request) {
	t, _, ok := h.inOrg(w, r)
	if !ok {
		return
	}
	if err := h.svc.Delete(r.Context(), t.ID); err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handlers) listGrants(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseParam(w, r, "id", "capability id")
	if !ok {
		return
	}
	grants, err := h.svc.ListGrants(r.Context(), capID)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, grantListResponse{Data: grants})
}

func (h *handlers) grant(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseParam(w, r, "id", "capability id")
	if !ok {
		return
	}
	toolID, ok := parseParam(w, r, "toolID", "tool id")
	if !ok {
		return
	}
	g, err := h.svc.Grant(r.Context(), capID, toolID, principalID(r))
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, grantResponse{Data: g})
}

func (h *handlers) revoke(w http.ResponseWriter, r *http.Request) {
	capID, ok := parseParam(w, r, "id", "capability id")
	if !ok {
		return
	}
	toolID, ok := parseParam(w, r, "toolID", "tool id")
	if !ok {
		return
	}
	if err := h.svc.Revoke(r.Context(), capID, toolID); err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func parseParam(w http.ResponseWriter, r *http.Request, name, label string) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, name))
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

// ── app-context descriptors (P-206) ──────────────────────────────────────────

type descriptorResponse struct {
	Data *ContextDescriptor `json:"data"`
}

type descriptorListResponse struct {
	Data []*ContextDescriptor `json:"data"`
}

type descriptorRequest struct {
	ContextType    string         `json:"context_type"`
	Scope          ContextScope   `json:"scope"`
	PinnedTools    []string       `json:"pinned_tools,omitempty"`
	PrefetchTool   string         `json:"prefetch_tool,omitempty"`
	PrefetchArgs   map[string]any `json:"prefetch_args,omitempty"`
	DigestFields   []DigestField  `json:"digest_fields,omitempty"`
	DigestMaxChars int            `json:"digest_max_chars,omitempty"`
}

func (h *handlers) upsertDescriptor(w http.ResponseWriter, r *http.Request) {
	orgID, ok := parseParam(w, r, "id", "organization id")
	if !ok {
		return
	}
	var req descriptorRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return
	}
	d, err := h.svc.UpsertDescriptor(r.Context(), DescriptorInput{
		OrgID:          orgID,
		ContextType:    req.ContextType,
		Scope:          req.Scope,
		PinnedTools:    req.PinnedTools,
		PrefetchTool:   req.PrefetchTool,
		PrefetchArgs:   req.PrefetchArgs,
		DigestFields:   req.DigestFields,
		DigestMaxChars: req.DigestMaxChars,
		ActorID:        principalID(r),
	})
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, descriptorResponse{Data: d})
}

func (h *handlers) listDescriptors(w http.ResponseWriter, r *http.Request) {
	orgID, ok := parseParam(w, r, "id", "organization id")
	if !ok {
		return
	}
	out, err := h.svc.ListDescriptors(r.Context(), orgID)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	if out == nil {
		out = []*ContextDescriptor{}
	}
	writeJSON(w, http.StatusOK, descriptorListResponse{Data: out})
}

func (h *handlers) deleteDescriptor(w http.ResponseWriter, r *http.Request) {
	orgID, ok := parseParam(w, r, "id", "organization id")
	if !ok {
		return
	}
	if err := h.svc.DeleteDescriptor(r.Context(), orgID, chi.URLParam(r, "contextType")); err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
