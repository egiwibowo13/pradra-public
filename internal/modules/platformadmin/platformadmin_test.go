package platformadmin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

type fakeCounters struct{}

func (fakeCounters) OrgCountByStatus(context.Context) (map[string]int, error) {
	return map[string]int{"active": 3, "suspended": 1}, nil
}
func (fakeCounters) UserCountByStatus(context.Context) (map[string]int, error) {
	return map[string]int{"active": 10, "deactivated": 2}, nil
}
func (fakeCounters) SubscriptionCountByPlan(context.Context) ([]PlanCount, error) {
	return []PlanCount{{Code: "regular", Name: "Regular", Count: 4}}, nil
}

func TestOverviewAggregates(t *testing.T) {
	svc := NewService(fakeCounters{})
	ov, err := svc.Overview(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if ov.Orgs["active"] != 3 || ov.Users["deactivated"] != 2 || ov.Subscriptions[0].Count != 4 {
		t.Fatalf("unexpected overview: %+v", ov)
	}
}

// denyAll authorizer rejects every Check (simulates a non-platform_admin).
type denyAll struct{}

func (denyAll) Check(context.Context, uuid.UUID, string, string, []uuid.UUID) (bool, error) {
	return false, nil
}

func TestOverviewForbiddenForNonAdmin(t *testing.T) {
	r := chi.NewRouter()
	// Inject a principal so the gate reaches the Check (which denies).
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			ctx := httpserver.WithPrincipal(req.Context(), httpserver.Principal{UserID: uuid.NewString()})
			next.ServeHTTP(w, req.WithContext(ctx))
		})
	})
	MountRoutes(r, NewService(fakeCounters{}), denyAll{})

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/overview", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
}

func TestOverviewOKWithNilAuthz(t *testing.T) {
	r := chi.NewRouter()
	MountRoutes(r, NewService(fakeCounters{}), nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/overview", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var body overviewResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Data == nil || body.Data.Orgs["active"] != 3 {
		t.Fatalf("unexpected body: %s", rec.Body.String())
	}
}
