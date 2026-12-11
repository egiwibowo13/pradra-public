// Package platformadmin serves the super-admin (platform_admin) console
// aggregate view (P-193): counts of organizations by status, users by status,
// and subscriptions by plan, in one read.
//
// Decoupling via structural typing (same pattern as subscription/secretstore):
// this module declares a small Counters port that the organization, user, and
// subscription services satisfy by method-shape through a thin adapter wired in
// cmd/aiforge/main.go. platformadmin imports none of those modules.
package platformadmin

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// PlanCount is the number of orgs subscribed to a plan.
type PlanCount struct {
	Code  string `json:"code"`
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// Overview is the platform-wide aggregate returned by GET /admin/overview.
type Overview struct {
	Orgs          map[string]int `json:"orgs"`          // status -> count
	Users         map[string]int `json:"users"`         // status -> count
	Subscriptions []PlanCount    `json:"subscriptions"` // per plan
}

// Counters is the read port the console needs, satisfied by an adapter over the
// organization/user/subscription services.
type Counters interface {
	OrgCountByStatus(ctx context.Context) (map[string]int, error)
	UserCountByStatus(ctx context.Context) (map[string]int, error)
	SubscriptionCountByPlan(ctx context.Context) ([]PlanCount, error)
}

// Service builds the overview from the injected counters.
type Service struct {
	counters Counters
}

// NewService builds a Service over the given counters port.
func NewService(counters Counters) *Service { return &Service{counters: counters} }

// Overview aggregates the three counts.
func (s *Service) Overview(ctx context.Context) (*Overview, error) {
	orgs, err := s.counters.OrgCountByStatus(ctx)
	if err != nil {
		return nil, err
	}
	users, err := s.counters.UserCountByStatus(ctx)
	if err != nil {
		return nil, err
	}
	subs, err := s.counters.SubscriptionCountByPlan(ctx)
	if err != nil {
		return nil, err
	}
	return &Overview{Orgs: orgs, Users: users, Subscriptions: subs}, nil
}

// MountRoutes registers GET /admin/overview, gated on platform-wide admin.
// authz may be nil in tests.
func MountRoutes(r chi.Router, svc *Service, authz httpserver.Authorizer) {
	h := &handlers{svc: svc}
	r.With(httpserver.RequirePermission(authz, "admin", "platform", nil)).
		Get("/admin/overview", h.overview)
}

type handlers struct {
	svc *Service
}

type overviewResponse struct {
	Data *Overview `json:"data"`
}

func (h *handlers) overview(w http.ResponseWriter, r *http.Request) {
	ov, err := h.svc.Overview(r.Context())
	if err != nil {
		httpserver.WriteDomainError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(overviewResponse{Data: ov})
}
