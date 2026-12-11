package budget

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// MountRoutes registers the budget management + spend-reporting routes
// (P-145, RBAC-gated + org-scoped as of P-149). Routes live under
// /organizations/{id}/generative-budgets, not the old flat
// /generative-budgets: the flat shape had no RBAC check and no org filter at
// all, so any authenticated user of any org could list every org's budgets,
// capability ids, and USD/token limits — a real cross-tenant read, not a
// hypothetical. authz may be nil to disable RBAC (tests), same convention as
// secretstore/modeladapter/finetune.
func MountRoutes(r chi.Router, svc *Service, authz httpserver.Authorizer) {
	h := &handlers{svc: svc}

	orgScope := func(r *http.Request) []uuid.UUID {
		if id, err := uuid.Parse(chi.URLParam(r, "id")); err == nil {
			return []uuid.UUID{id}
		}
		return nil
	}
	guard := func() func(http.Handler) http.Handler {
		return httpserver.RequirePermission(authz, "manage", "budget", orgScope)
	}

	r.With(guard()).Post("/organizations/{id}/generative-budgets", h.upsert)
	r.With(guard()).Get("/organizations/{id}/generative-budgets", h.list)
	r.With(guard()).Get("/organizations/{id}/generative-budgets/{budgetID}", h.get)
	r.With(guard()).Delete("/organizations/{id}/generative-budgets/{budgetID}", h.delete)
	r.With(guard()).Get("/organizations/{id}/generative-budgets/spend/{capability_id}", h.spend)
}

type handlers struct {
	svc *Service
}

type budgetResponse struct {
	Data *Budget `json:"data"`
}

type budgetListResponse struct {
	Data []*Budget `json:"data"`
}

type spendResponse struct {
	Data map[string]Spend `json:"data"`
}

// upsertRequest is the create/replace budget body. capability_id is required
// for a capability-scoped budget; org_id is never read from the body — an
// org-scoped budget always targets the org in the path, so a caller cannot
// use a valid token for org A to write org B's budget by naming it in the
// body.
type upsertRequest struct {
	Scope        Scope    `json:"scope"`
	CapabilityID *string  `json:"capability_id,omitempty"`
	LimitUSD     *float64 `json:"limit_usd,omitempty"`
	LimitTokens  *int64   `json:"limit_tokens,omitempty"`
	Enabled      *bool    `json:"enabled,omitempty"`
}

func (h *handlers) upsert(w http.ResponseWriter, r *http.Request) {
	orgID, ok := parseOrgID(w, r)
	if !ok {
		return
	}
	var req upsertRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return
	}
	capID, ok := optionalUUID(w, r, req.CapabilityID, "capability_id")
	if !ok {
		return
	}

	in := UpsertBudgetInput{
		Scope:       req.Scope,
		LimitUSD:    req.LimitUSD,
		LimitTokens: req.LimitTokens,
		Enabled:     true,
		ActorID:     principalID(r),
	}
	if req.Enabled != nil {
		in.Enabled = *req.Enabled
	}

	switch req.Scope {
	case ScopeOrg:
		in.OrgID = &orgID
	case ScopeCapability:
		if capID == nil {
			httpserver.WriteError(w, r, http.StatusUnprocessableEntity, httpserver.CodeValidation, "capability_id is required for a capability budget")
			return
		}
		capOrgID, err := h.svc.OrgOfCapability(r.Context(), *capID)
		if err != nil {
			httpserver.WriteDomainError(w, r, err)
			return
		}
		if capOrgID != orgID {
			httpserver.WriteError(w, r, http.StatusNotFound, httpserver.CodeNotFound, "capability not found")
			return
		}
		in.CapabilityID = capID
	default:
		httpserver.WriteError(w, r, http.StatusUnprocessableEntity, httpserver.CodeValidation, "scope must be 'capability' or 'org'")
		return
	}

	b, err := h.svc.UpsertBudget(r.Context(), in)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, budgetResponse{Data: b})
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	orgID, ok := parseOrgID(w, r)
	if !ok {
		return
	}
	bs, err := h.svc.ListBudgets(r.Context(), orgID)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, budgetListResponse{Data: bs})
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	b, ok := h.loadScoped(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, budgetResponse{Data: b})
}

func (h *handlers) delete(w http.ResponseWriter, r *http.Request) {
	b, ok := h.loadScoped(w, r)
	if !ok {
		return
	}
	if err := h.svc.DeleteBudget(r.Context(), b.ID); err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handlers) spend(w http.ResponseWriter, r *http.Request) {
	orgID, ok := parseOrgID(w, r)
	if !ok {
		return
	}
	capID, ok := pathUUID(w, r, "capability_id")
	if !ok {
		return
	}
	capOrgID, err := h.svc.OrgOfCapability(r.Context(), capID)
	if err != nil || capOrgID != orgID {
		httpserver.WriteError(w, r, http.StatusNotFound, httpserver.CodeNotFound, "capability not found")
		return
	}
	writeJSON(w, http.StatusOK, spendResponse{Data: h.svc.Spend(r.Context(), capID)})
}

// loadScoped fetches the budget named in the path and confirms it belongs to
// the org in the path — a cross-org id is answered not-found, never with the
// other org's row (same convention as secretstore.loadScoped).
func (h *handlers) loadScoped(w http.ResponseWriter, r *http.Request) (*Budget, bool) {
	orgID, ok := parseOrgID(w, r)
	if !ok {
		return nil, false
	}
	id, ok := pathUUID(w, r, "budgetID")
	if !ok {
		return nil, false
	}
	b, err := h.svc.GetBudget(r.Context(), id)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return nil, false
	}
	budgetOrgID, ok := h.svc.OrgOfBudget(r.Context(), b)
	if !ok || budgetOrgID != orgID {
		httpserver.WriteError(w, r, http.StatusNotFound, httpserver.CodeNotFound, "budget not found")
		return nil, false
	}
	return b, true
}

func parseOrgID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	return pathUUID(w, r, "id")
}

func optionalUUID(w http.ResponseWriter, r *http.Request, raw *string, field string) (*uuid.UUID, bool) {
	if raw == nil || *raw == "" {
		return nil, true
	}
	id, err := uuid.Parse(*raw)
	if err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid "+field+": must be a UUID")
		return nil, false
	}
	return &id, true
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
