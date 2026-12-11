package subscription

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// MountRoutes registers the subscription routes (P-190). Registered directly
// (not under a shared r.Route block) per §6.3. authz may be nil to disable RBAC
// (tests).
//
// The plan catalog is platform-level: gated on manage:subscription_plan with a
// nil scope resolver (platform_admin only), the same shape as create:organization
// and admin:platform. The org subscription card is readable by that org's
// org_admin (read:organization, org-scoped); changing an org's plan is
// platform-only — there is deliberately no free self-serve upgrade endpoint
// (P-191 payment drives ChangePlan after a charge).
func MountRoutes(r chi.Router, svc *Service, authz httpserver.Authorizer) {
	h := &handlers{svc: svc, authz: authz}

	orgScope := func(r *http.Request) []uuid.UUID {
		if id, err := uuid.Parse(chi.URLParam(r, "id")); err == nil {
			return []uuid.UUID{id}
		}
		return nil
	}
	platformGuard := func() func(http.Handler) http.Handler {
		return httpserver.RequirePermission(authz, "manage", "subscription_plan", nil)
	}

	r.With(platformGuard()).Post("/subscription-plans", h.createPlan)
	// Listing plans is the org-facing pricing catalog (Subscription/Billing
	// pages): any authenticated user may read ACTIVE plans. include_inactive is
	// gated to platform admins inside the handler.
	r.With(requireAuth(authz)).Get("/subscription-plans", h.listPlans)
	// Public pricing catalog: the marketing landing page is unauthenticated (and
	// prerendered), so it cannot read the route above. This one is anonymous,
	// read-only, ACTIVE plans only, and trimmed to marketing-safe fields
	// (no ids, no actor/audit columns) — see publicPlan. Mounted under
	// /api/v1/public/, the prefix httpserver.Auth exempts.
	r.Get("/public/subscription-plans", h.listPublicPlans)
	r.With(platformGuard()).Get("/subscription-plans/{planID}", h.getPlan)
	r.With(platformGuard()).Patch("/subscription-plans/{planID}", h.updatePlan)
	r.With(platformGuard()).Delete("/subscription-plans/{planID}", h.deletePlan)

	r.With(httpserver.RequirePermission(authz, "read", "organization", orgScope)).
		Get("/organizations/{id}/subscription", h.getOrgSubscription)
	// Plan change is platform-admin only (no free self-serve upgrade).
	r.With(platformGuard()).Put("/organizations/{id}/subscription", h.changePlan)
}

type handlers struct {
	svc   *Service
	authz httpserver.Authorizer
}

// requireAuth rejects anonymous requests (401) but demands no specific
// permission — used for the org-facing pricing catalog. A nil authorizer
// disables enforcement (test bypass), matching RequirePermission.
func requireAuth(authz httpserver.Authorizer) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if authz == nil {
				next.ServeHTTP(w, r)
				return
			}
			if httpserver.PrincipalFromContext(r.Context()).UserID == "" {
				httpserver.WriteError(w, r, http.StatusUnauthorized, httpserver.CodeUnauthorized, "not authenticated")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

type planResponse struct {
	Data *Plan `json:"data"`
}

type planListResponse struct {
	Data []*Plan `json:"data"`
}

type subResponse struct {
	Data *OrgSubscription `json:"data"`
}

type planUpsertRequest struct {
	Code        *string      `json:"code,omitempty"`
	Name        *string      `json:"name,omitempty"`
	Description *string      `json:"description,omitempty"`
	Limits      *Limits      `json:"limits,omitempty"`
	IsDefault   *bool        `json:"is_default,omitempty"`
	IsActive    *bool        `json:"is_active,omitempty"`
	Prices      *[]PlanPrice `json:"prices,omitempty"`
	SortOrder   *int         `json:"sort_order,omitempty"`
}

func (h *handlers) createPlan(w http.ResponseWriter, r *http.Request) {
	var req planUpsertRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return
	}
	in := CreatePlanInput{ActorID: principalID(r)}
	if req.Code != nil {
		in.Code = *req.Code
	}
	if req.Name != nil {
		in.Name = *req.Name
	}
	if req.Description != nil {
		in.Description = *req.Description
	}
	if req.Limits != nil {
		in.Limits = *req.Limits
	}
	in.IsDefault = req.IsDefault != nil && *req.IsDefault
	in.IsActive = req.IsActive == nil || *req.IsActive // default active
	if req.Prices != nil {
		in.Prices = *req.Prices
	}
	if req.SortOrder != nil {
		in.SortOrder = *req.SortOrder
	}
	p, err := h.svc.CreatePlan(r.Context(), in)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, planResponse{Data: p})
}

func (h *handlers) listPlans(w http.ResponseWriter, r *http.Request) {
	includeInactive := r.URL.Query().Get("include_inactive") == "true"
	// Inactive/draft plans are catalog-management detail: only platform admins
	// (manage:subscription_plan) may see them. A non-admin silently gets active
	// plans only rather than a 403, so the pricing pages keep working.
	if includeInactive && !h.isPlatformAdmin(r) {
		includeInactive = false
	}
	ps, err := h.svc.ListPlans(r.Context(), includeInactive)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, planListResponse{Data: ps})
}

// publicPlan is the anonymous-facing projection of a Plan: what a pricing page
// needs and nothing more. Ids and audit columns are deliberately dropped — an
// unauthenticated caller has no use for them, and a plan id is the handle the
// platform-admin mutation routes take.
type publicPlan struct {
	Code        string      `json:"code"`
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Limits      Limits      `json:"limits"`
	IsDefault   bool        `json:"is_default"`
	Prices      []PlanPrice `json:"prices"`
	SortOrder   int         `json:"sort_order"`
}

type publicPlanListResponse struct {
	Data []publicPlan `json:"data"`
}

// listPublicPlans serves the unauthenticated pricing catalog. Inactive plans are
// never included — there is no include_inactive here by design.
func (h *handlers) listPublicPlans(w http.ResponseWriter, r *http.Request) {
	ps, err := h.svc.ListPlans(r.Context(), false)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	out := make([]publicPlan, 0, len(ps))
	for _, p := range ps {
		out = append(out, publicPlan{
			Code:        p.Code,
			Name:        p.Name,
			Description: p.Description,
			Limits:      p.Limits,
			IsDefault:   p.IsDefault,
			Prices:      p.Prices,
			SortOrder:   p.SortOrder,
		})
	}
	writeJSON(w, http.StatusOK, publicPlanListResponse{Data: out})
}

// isPlatformAdmin reports whether the request principal holds
// manage:subscription_plan. A nil authorizer (test bypass) reports true.
func (h *handlers) isPlatformAdmin(r *http.Request) bool {
	if h.authz == nil {
		return true
	}
	uid, err := uuid.Parse(httpserver.PrincipalFromContext(r.Context()).UserID)
	if err != nil {
		return false
	}
	ok, err := h.authz.Check(r.Context(), uid, "manage", "subscription_plan", nil)
	return err == nil && ok
}

func (h *handlers) getPlan(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "planID")
	if !ok {
		return
	}
	p, err := h.svc.GetPlan(r.Context(), id)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, planResponse{Data: p})
}

func (h *handlers) updatePlan(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "planID")
	if !ok {
		return
	}
	var req planUpsertRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return
	}
	in := UpdatePlanInput{
		Name:        req.Name,
		Description: req.Description,
		Limits:      req.Limits,
		IsDefault:   req.IsDefault,
		IsActive:    req.IsActive,
		Prices:      req.Prices,
		SortOrder:   req.SortOrder,
		ActorID:     principalID(r),
	}
	p, err := h.svc.UpdatePlan(r.Context(), id, in)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, planResponse{Data: p})
}

func (h *handlers) deletePlan(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "planID")
	if !ok {
		return
	}
	if err := h.svc.DeletePlan(r.Context(), id); err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handlers) getOrgSubscription(w http.ResponseWriter, r *http.Request) {
	orgID, ok := pathUUID(w, r, "id")
	if !ok {
		return
	}
	sub, err := h.svc.GetOrgSubscription(r.Context(), orgID)
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, subResponse{Data: sub})
}

type changePlanRequest struct {
	PlanID string `json:"plan_id"`
}

func (h *handlers) changePlan(w http.ResponseWriter, r *http.Request) {
	orgID, ok := pathUUID(w, r, "id")
	if !ok {
		return
	}
	var req changePlanRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpserver.WriteError(w, r, http.StatusBadRequest, httpserver.CodeValidation, "invalid JSON body")
		return
	}
	planID, err := uuid.Parse(req.PlanID)
	if err != nil {
		httpserver.WriteError(w, r, http.StatusUnprocessableEntity, httpserver.CodeValidation, "plan_id must be a UUID")
		return
	}
	sub, err := h.svc.ChangePlan(r.Context(), orgID, planID, principalID(r))
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, subResponse{Data: sub})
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
