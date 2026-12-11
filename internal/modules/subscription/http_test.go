package subscription

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

func newRouter(svc *Service) *chi.Mux {
	r := chi.NewRouter()
	MountRoutes(r, svc, nil) // nil authz = RBAC disabled for the test
	return r
}

func do(t *testing.T, r http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestHTTPCreateAndListPlans(t *testing.T) {
	repo := newFakeRepo()
	r := newRouter(NewService(repo))

	rec := do(t, r, http.MethodPost, "/subscription-plans", planUpsertRequest{
		Code: strptr("starter"), Name: strptr("Starter"),
		Limits: &Limits{"max_solutions": 2}, IsDefault: boolptr(true),
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create plan: want 201, got %d (%s)", rec.Code, rec.Body.String())
	}

	rec = do(t, r, http.MethodGet, "/subscription-plans", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list plans: want 200, got %d", rec.Code)
	}
	var lr planListResponse
	json.Unmarshal(rec.Body.Bytes(), &lr)
	if len(lr.Data) != 1 || lr.Data[0].Code != "starter" {
		t.Fatalf("unexpected list: %+v", lr.Data)
	}
}

func TestHTTPRejectsBadLimitKey(t *testing.T) {
	r := newRouter(NewService(newFakeRepo()))
	rec := do(t, r, http.MethodPost, "/subscription-plans", planUpsertRequest{
		Code: strptr("x"), Name: strptr("X"), Limits: &Limits{"bogus": 1},
	})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("want 422 for bad limit key, got %d (%s)", rec.Code, rec.Body.String())
	}
}

func TestHTTPGetOrgSubscription(t *testing.T) {
	repo := newFakeRepo()
	repo.addPlan(&Plan{Code: "regular", Name: "Regular", IsDefault: true, IsActive: true,
		Limits: Limits{"max_solutions": 1}})
	r := newRouter(NewService(repo))
	org := uuid.New()

	rec := do(t, r, http.MethodGet, "/organizations/"+org.String()+"/subscription", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get subscription: want 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	var sr subResponse
	json.Unmarshal(rec.Body.Bytes(), &sr)
	if sr.Data == nil || sr.Data.Plan == nil || sr.Data.Plan.Code != "regular" {
		t.Fatalf("expected regular plan attached, got %+v", sr.Data)
	}
}

func TestHTTPChangePlan(t *testing.T) {
	repo := newFakeRepo()
	repo.addPlan(&Plan{Code: "regular", Name: "Regular", IsDefault: true, IsActive: true})
	pro := repo.addPlan(&Plan{Code: "pro", Name: "Pro", IsActive: true, Limits: Limits{"max_solutions": 10}})
	svc := NewService(repo)
	r := newRouter(svc)
	org := uuid.New()
	// seed default sub
	svc.GetOrgSubscription(context.Background(), org)

	rec := do(t, r, http.MethodPut, "/organizations/"+org.String()+"/subscription",
		changePlanRequest{PlanID: pro.ID.String()})
	if rec.Code != http.StatusOK {
		t.Fatalf("change plan: want 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	var sr subResponse
	json.Unmarshal(rec.Body.Bytes(), &sr)
	if sr.Data.PlanID != pro.ID {
		t.Fatalf("plan not changed: %+v", sr.Data)
	}
}

func strptr(s string) *string { return &s }
func boolptr(b bool) *bool    { return &b }

// The public catalog must serve anonymous callers, expose only active plans,
// and never leak the plan id (the handle the admin mutation routes take).
func TestHTTPPublicPlansOmitsIDsAndInactive(t *testing.T) {
	repo := newFakeRepo()
	r := newRouter(NewService(repo))

	rec := do(t, r, http.MethodPost, "/subscription-plans", planUpsertRequest{
		Code: strptr("pro"), Name: strptr("Pro"),
		Limits: &Limits{"max_solutions": 10},
		Prices: &[]PlanPrice{{Currency: "IDR", Amount: 150000}},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: want 201, got %d (%s)", rec.Code, rec.Body.String())
	}
	rec = do(t, r, http.MethodPost, "/subscription-plans", planUpsertRequest{
		Code: strptr("draft"), Name: strptr("Draft"), IsActive: boolptr(false),
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create inactive: want 201, got %d (%s)", rec.Code, rec.Body.String())
	}

	rec = do(t, r, http.MethodGet, "/public/subscription-plans", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("public list: want 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	var lr publicPlanListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &lr); err != nil {
		t.Fatal(err)
	}
	if len(lr.Data) != 1 || lr.Data[0].Code != "pro" {
		t.Fatalf("want only the active plan, got %+v", lr.Data)
	}
	if len(lr.Data[0].Prices) != 1 || lr.Data[0].Prices[0].Amount != 150000 {
		t.Fatalf("price not carried: %+v", lr.Data[0].Prices)
	}
	if bytes.Contains(rec.Body.Bytes(), []byte(`"id"`)) ||
		bytes.Contains(rec.Body.Bytes(), []byte(`"created_by"`)) {
		t.Fatalf("public payload leaks internal fields: %s", rec.Body.String())
	}
}

// denyAuthorizer answers false for every check: a regular (non platform_admin)
// user.
type denyAuthorizer struct{}

func (denyAuthorizer) Check(context.Context, uuid.UUID, string, string, []uuid.UUID) (bool, error) {
	return false, nil
}

// A user without manage:subscription_plan must not reach any catalog mutation
// route, must not read a single plan by id, and must not change an org's plan
// (there is deliberately no free self-serve upgrade). The org-facing pricing
// list stays readable, but include_inactive is downgraded rather than honored —
// draft plans are catalog-management detail.
func TestHTTPPlanCatalogIsPlatformAdminOnly(t *testing.T) {
	repo := newFakeRepo()
	svc := NewService(repo)
	admin := chi.NewRouter()
	MountRoutes(admin, svc, nil)
	rec := do(t, admin, http.MethodPost, "/subscription-plans", planUpsertRequest{
		Code: strptr("draft"), Name: strptr("Draft"), IsActive: boolptr(false),
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("seed: want 201, got %d (%s)", rec.Code, rec.Body.String())
	}
	var pr planResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &pr); err != nil {
		t.Fatal(err)
	}
	planID := pr.Data.ID.String()

	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			ctx := httpserver.WithPrincipal(req.Context(),
				httpserver.Principal{UserID: uuid.NewString()})
			next.ServeHTTP(w, req.WithContext(ctx))
		})
	})
	MountRoutes(r, svc, denyAuthorizer{})

	orgID := uuid.NewString()
	for _, tc := range []struct{ method, path string }{
		{http.MethodPost, "/subscription-plans"},
		{http.MethodGet, "/subscription-plans/" + planID},
		{http.MethodPatch, "/subscription-plans/" + planID},
		{http.MethodDelete, "/subscription-plans/" + planID},
		{http.MethodPut, "/organizations/" + orgID + "/subscription"},
	} {
		rec := do(t, r, tc.method, tc.path, planUpsertRequest{Name: strptr("x")})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s %s: want 403, got %d (%s)", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}

	// The pricing list stays readable, but only its active plans.
	rec = do(t, r, http.MethodGet, "/subscription-plans?include_inactive=true", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: want 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	var lr planListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &lr); err != nil {
		t.Fatal(err)
	}
	if len(lr.Data) != 0 {
		t.Fatalf("inactive plan leaked to a non-admin: %+v", lr.Data)
	}
}
