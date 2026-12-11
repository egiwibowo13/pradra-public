package rbac

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// newHTTPTestRouter mounts the rbac routes with a middleware that injects
// userID as the principal (or no principal at all when userID is uuid.Nil),
// mirroring the real Auth middleware's context contract without needing a
// token verifier.
func newHTTPTestRouter(svc *Service, userID uuid.UUID) http.Handler {
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			if userID != uuid.Nil {
				ctx = httpserver.WithPrincipal(ctx, httpserver.Principal{UserID: userID.String()})
			}
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	})
	r.Route("/api/v1", func(r chi.Router) {
		MountRoutes(r, svc, nil)
	})
	return r
}

func decodeAllowed(t *testing.T, rec *httptest.ResponseRecorder) bool {
	t.Helper()
	var body struct {
		Allowed bool `json:"allowed"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode permission response: %v", err)
	}
	return body.Allowed
}

func TestHTTPMyPermissionAllowedAtScope(t *testing.T) {
	f := newFakeRepo()
	role := seedRole(f, "org_admin", ScopeOrganization, "create:workspace")
	uid, orgID := uuid.New(), uuid.New()
	f.assignments[uid] = []AssignRoleInput{{UserID: uid, RoleID: role.ID, ScopeType: ScopeOrganization, ScopeID: &orgID}}
	h := newHTTPTestRouter(NewService(f), uid)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet,
		"/api/v1/me/permissions?action=create&resource=workspace&scope_id="+orgID.String(), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	if !decodeAllowed(t, rec) {
		t.Fatal("expected allowed=true")
	}
}

func TestHTTPMyPermissionDeniedWithoutRole(t *testing.T) {
	uid := uuid.New()
	h := newHTTPTestRouter(NewService(newFakeRepo()), uid)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet,
		"/api/v1/me/permissions?action=create&resource=organization", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	if decodeAllowed(t, rec) {
		t.Fatal("expected allowed=false for a user with no roles")
	}
}

// TestHTTPMyPermissionOrgScopedDeniedForOtherOrg verifies the exact case
// motivating this endpoint (P-109 follow-up): an org_admin scoped to their
// own org must not be reported as allowed to create a workspace in someone
// else's org.
func TestHTTPMyPermissionOrgScopedDeniedForOtherOrg(t *testing.T) {
	f := newFakeRepo()
	role := seedRole(f, "org_admin", ScopeOrganization, "create:workspace")
	uid, ownOrgID, otherOrgID := uuid.New(), uuid.New(), uuid.New()
	f.assignments[uid] = []AssignRoleInput{{UserID: uid, RoleID: role.ID, ScopeType: ScopeOrganization, ScopeID: &ownOrgID}}
	h := newHTTPTestRouter(NewService(f), uid)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet,
		"/api/v1/me/permissions?action=create&resource=workspace&scope_id="+otherOrgID.String(), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	if decodeAllowed(t, rec) {
		t.Fatal("expected allowed=false for another organization's scope")
	}
}

func TestHTTPMyPermissionRequiresAuth(t *testing.T) {
	h := newHTTPTestRouter(NewService(newFakeRepo()), uuid.Nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet,
		"/api/v1/me/permissions?action=create&resource=organization", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

func TestHTTPMyPermissionRequiresActionAndResource(t *testing.T) {
	uid := uuid.New()
	h := newHTTPTestRouter(NewService(newFakeRepo()), uid)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/me/permissions?action=create", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400, body=%s", rec.Code, rec.Body.String())
	}
}

func TestHTTPMyPermissionRejectsInvalidScopeID(t *testing.T) {
	uid := uuid.New()
	h := newHTTPTestRouter(NewService(newFakeRepo()), uid)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet,
		"/api/v1/me/permissions?action=create&resource=organization&scope_id=not-a-uuid", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400, body=%s", rec.Code, rec.Body.String())
	}
}
