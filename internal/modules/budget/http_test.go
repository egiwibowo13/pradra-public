package budget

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

// scopedMemRepo extends memRepo with the capability->org mapping ListBudgets
// needs to scope a capability budget to an org, mirroring what the real
// repository resolves via the capability_model_pins/model_adapters join.
type scopedMemRepo struct {
	*memRepo
	capOrg map[uuid.UUID]uuid.UUID
}

func (r *scopedMemRepo) ListBudgets(_ context.Context, orgID uuid.UUID) ([]*Budget, error) {
	var out []*Budget
	for _, b := range r.byID {
		if b.Scope == ScopeOrg && b.OrgID != nil && *b.OrgID == orgID {
			out = append(out, b)
			continue
		}
		if b.Scope == ScopeCapability && b.CapabilityID != nil {
			if capOrgID, ok := r.capOrg[*b.CapabilityID]; ok && capOrgID == orgID {
				out = append(out, b)
			}
		}
	}
	return out, nil
}

// newBudgetTestRouter builds a router over an in-memory service. A nil authz
// disables RBAC (same convention as secretstore/modeladapter); a non-nil
// fakeAuthorizer both enforces RBAC and injects a principal so
// RequirePermission doesn't short-circuit with 401 before reaching it.
func newBudgetTestRouter(authz *fakeAuthorizer) (*chi.Mux, *Service, *scopedMemRepo) {
	repo := &scopedMemRepo{memRepo: newMemRepo(), capOrg: map[uuid.UUID]uuid.UUID{}}
	svc := NewService(repo)
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			ctx := httpserver.WithPrincipal(req.Context(), httpserver.Principal{UserID: uuid.New().String()})
			next.ServeHTTP(w, req.WithContext(ctx))
		})
	})
	if authz != nil {
		MountRoutes(r, svc, authz)
	} else {
		MountRoutes(r, svc, nil)
	}
	return r, svc, repo
}

type fakeAuthorizer struct {
	check func(ctx context.Context, userID uuid.UUID, action, resource string, scopeIDs []uuid.UUID) (bool, error)
}

func (f fakeAuthorizer) Check(ctx context.Context, userID uuid.UUID, action, resource string, scopeIDs []uuid.UUID) (bool, error) {
	return f.check(ctx, userID, action, resource, scopeIDs)
}

func doBudgetJSON(t *testing.T, r http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestHTTPRBACGateDenies(t *testing.T) {
	denyAll := &fakeAuthorizer{check: func(context.Context, uuid.UUID, string, string, []uuid.UUID) (bool, error) {
		return false, nil
	}}
	r, _, _ := newBudgetTestRouter(denyAll)
	orgID := uuid.New()

	rec := doBudgetJSON(t, r, http.MethodGet, "/organizations/"+orgID.String()+"/generative-budgets", nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("denied list status = %d, want 403, body=%s", rec.Code, rec.Body.String())
	}
}

func TestHTTPUpsertOrgBudgetUsesPathOrgNotBody(t *testing.T) {
	r, _, _ := newBudgetTestRouter(nil)
	orgID := uuid.New()

	rec := doBudgetJSON(t, r, http.MethodPost, "/organizations/"+orgID.String()+"/generative-budgets", upsertRequest{
		Scope: ScopeOrg, LimitUSD: usd(100),
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("upsert org budget status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var created budgetResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if created.Data.OrgID == nil || *created.Data.OrgID != orgID {
		t.Fatalf("org budget org_id = %v, want %s", created.Data.OrgID, orgID)
	}
}

func TestHTTPUpsertCapabilityBudgetCrossOrgIsNotFound(t *testing.T) {
	r, svc, repo := newBudgetTestRouter(nil)
	capID := uuid.New()
	realOrg := uuid.New()
	otherOrg := uuid.New()
	svc.SetOrgResolver(fakeOrg{orgID: realOrg})
	repo.capOrg[capID] = realOrg

	capIDStr := capID.String()
	rec := doBudgetJSON(t, r, http.MethodPost, "/organizations/"+otherOrg.String()+"/generative-budgets", upsertRequest{
		Scope: ScopeCapability, CapabilityID: &capIDStr, LimitUSD: usd(10),
	})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-org capability budget create status = %d, want 404, body=%s", rec.Code, rec.Body.String())
	}
}

func TestHTTPListScopesToOrg(t *testing.T) {
	r, svc, repo := newBudgetTestRouter(nil)
	orgA, orgB := uuid.New(), uuid.New()
	capA, capB := uuid.New(), uuid.New()
	repo.capOrg[capA] = orgA
	repo.capOrg[capB] = orgB

	svc.SetOrgResolver(fakeOrg{orgID: orgA})
	capAStr := capA.String()
	doBudgetJSON(t, r, http.MethodPost, "/organizations/"+orgA.String()+"/generative-budgets", upsertRequest{
		Scope: ScopeCapability, CapabilityID: &capAStr, LimitUSD: usd(10),
	})

	svc.SetOrgResolver(fakeOrg{orgID: orgB})
	capBStr := capB.String()
	doBudgetJSON(t, r, http.MethodPost, "/organizations/"+orgB.String()+"/generative-budgets", upsertRequest{
		Scope: ScopeCapability, CapabilityID: &capBStr, LimitUSD: usd(20),
	})

	rec := doBudgetJSON(t, r, http.MethodGet, "/organizations/"+orgA.String()+"/generative-budgets", nil)
	var listed budgetListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(listed.Data) != 1 || listed.Data[0].CapabilityID == nil || *listed.Data[0].CapabilityID != capA {
		t.Fatalf("org A list = %+v, want only capA's budget", listed.Data)
	}
}

func TestHTTPCrossOrgGetDeleteIsNotFound(t *testing.T) {
	r, svc, repo := newBudgetTestRouter(nil)
	orgA, orgB := uuid.New(), uuid.New()
	capID := uuid.New()
	repo.capOrg[capID] = orgA
	svc.SetOrgResolver(fakeOrg{orgID: orgA})

	capIDStr := capID.String()
	rec := doBudgetJSON(t, r, http.MethodPost, "/organizations/"+orgA.String()+"/generative-budgets", upsertRequest{
		Scope: ScopeCapability, CapabilityID: &capIDStr, LimitUSD: usd(10),
	})
	var created budgetResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &created)

	rec = doBudgetJSON(t, r, http.MethodGet, "/organizations/"+orgB.String()+"/generative-budgets/"+created.Data.ID.String(), nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-org get status = %d, want 404", rec.Code)
	}

	rec = doBudgetJSON(t, r, http.MethodDelete, "/organizations/"+orgB.String()+"/generative-budgets/"+created.Data.ID.String(), nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-org delete status = %d, want 404", rec.Code)
	}
}
