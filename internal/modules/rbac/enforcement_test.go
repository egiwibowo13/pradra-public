package rbac

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/organization"
	"github.com/aiforge/aiforge/internal/modules/workspace"
	"github.com/aiforge/aiforge/internal/pkg/db"
	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

func testDSN() string {
	if v := os.Getenv("AIFORGE_DB_DSN"); v != "" {
		return v
	}
	return os.Getenv("TEST_DB_DSN")
}

func skipIfNoDB(t *testing.T) (*db.Pool, context.Context) {
	t.Helper()
	d := testDSN()
	if d == "" {
		t.Skip("AIFORGE_DB_DSN not set; skipping rbac integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	pool, err := db.New(ctx, d)
	if err != nil {
		t.Fatalf("db.New: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool, ctx
}

// roleIDByName looks up a seeded role id by name+scope directly from the DB.
func roleIDByName(ctx context.Context, pool *db.Pool, name string) uuid.UUID {
	var id uuid.UUID
	if err := pool.QueryRow(ctx,
		`SELECT id FROM roles WHERE name = $1 AND deleted_at IS NULL`, name).Scan(&id); err != nil {
		panic("seeded role " + name + " not found — run migrations: " + err.Error())
	}
	return id
}

func seedITUser(t *testing.T, ctx context.Context, pool *db.Pool) uuid.UUID {
	t.Helper()
	id := uuid.New()
	email := "rbac-it-" + id.String()[:8] + "@example.com"
	if _, err := pool.Exec(ctx,
		`INSERT INTO users (id, email, display_name, type) VALUES ($1, $2, 'R', 'standard')`,
		id, email); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, "DELETE FROM user_roles WHERE user_id = $1", id)
		_, _ = pool.Exec(ctx, "DELETE FROM users WHERE id = $1", id)
	})
	return id
}

func assignRoleDB(ctx context.Context, pool *db.Pool, userID, roleID uuid.UUID, scopeType string, scopeID *uuid.UUID) {
	_, err := pool.Exec(ctx,
		`INSERT INTO user_roles (user_id, role_id, scope_type, scope_id) VALUES ($1,$2,$3,$4)
		 ON CONFLICT DO NOTHING`,
		userID, roleID, scopeType, scopeID)
	if err != nil {
		panic("assign role: " + err.Error())
	}
}

func seedITOrg(t *testing.T, ctx context.Context, pool *db.Pool) uuid.UUID {
	t.Helper()
	id := uuid.New()
	slug := "rbac-org-" + id.String()[:8]
	if _, err := pool.Exec(ctx,
		`INSERT INTO organizations (id, name, slug, status) VALUES ($1, $2, $3, 'active')`,
		id, "RBAC Org "+slug, slug); err != nil {
		t.Fatalf("seed org: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM organizations WHERE id = $1", id) })
	return id
}

func seedITWorkspace(t *testing.T, ctx context.Context, pool *db.Pool, orgID uuid.UUID) uuid.UUID {
	t.Helper()
	id := uuid.New()
	slug := "rbac-ws-" + id.String()[:8]
	if _, err := pool.Exec(ctx,
		`INSERT INTO workspaces (id, organization_id, name, slug, status) VALUES ($1, $2, $3, $4, 'active')`,
		id, orgID, "RBAC WS "+slug, slug); err != nil {
		t.Fatalf("seed ws: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM workspaces WHERE id = $1", id) })
	return id
}

// newRouter builds a chi router with org+workspace routes enforced by rbacSvc,
// and a middleware that injects the given user as the principal.
func newEnforcementRouter(pool *db.Pool, rbacSvc *Service, userID uuid.UUID) http.Handler {
	orgSvc := organization.NewService(organization.NewRepository(pool))
	wsSvc := workspace.NewService(workspace.NewRepository(pool))
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := httpserver.WithPrincipal(r.Context(), httpserver.Principal{UserID: userID.String()})
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	})
	r.Route("/api/v1", func(r chi.Router) {
		organization.MountRoutesWithAuthz(r, orgSvc, rbacSvc)
		workspace.MountRoutesWithAuthz(r, wsSvc, rbacSvc)
	})
	return r
}

func doReq(t *testing.T, h http.Handler, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var r *http.Request
	if body != nil {
		b, _ := json.Marshal(body)
		r = httptest.NewRequest(method, target, bytes.NewReader(b))
		r.Header.Set("Content-Type", "application/json")
	} else {
		r = httptest.NewRequest(method, target, nil)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func TestEnforcementPlatformAdminCanCreateOrg(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	rbacSvc := NewService(NewRepository(pool))
	uid := seedITUser(t, ctx, pool)
	assignRoleDB(ctx, pool, uid, roleIDByName(ctx, pool, "platform_admin"), "platform", nil)
	h := newEnforcementRouter(pool, rbacSvc, uid)

	rec := doReq(t, h, http.MethodPost, "/api/v1/organizations",
		map[string]any{"name": "Enforce Org", "slug": "enforce-org-" + uuid.NewString()[:8]})
	if rec.Code != http.StatusCreated {
		t.Fatalf("platform_admin create org status = %d, want 201\nraw: %s", rec.Code, rec.Body.String())
	}
}

func TestEnforcementViewerDeniedWrite(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	rbacSvc := NewService(NewRepository(pool))
	uid := seedITUser(t, ctx, pool)
	orgID := seedITOrg(t, ctx, pool)
	wsID := seedITWorkspace(t, ctx, pool, orgID)
	// viewer at workspace scope.
	assignRoleDB(ctx, pool, uid, roleIDByName(ctx, pool, "viewer"), "workspace", &wsID)
	h := newEnforcementRouter(pool, rbacSvc, uid)

	// viewer cannot create an organization (no create:organization).
	rec := doReq(t, h, http.MethodPost, "/api/v1/organizations",
		map[string]any{"name": "X", "slug": "x-" + uuid.NewString()[:8]})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("viewer create org status = %d, want 403", rec.Code)
	}
	// viewer cannot create a workspace (no create:workspace).
	rec = doReq(t, h, http.MethodPost, "/api/v1/workspaces",
		map[string]any{"organization_id": orgID.String(), "name": "X", "slug": "xws-" + uuid.NewString()[:8]})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("viewer create workspace status = %d, want 403", rec.Code)
	}
	// viewer can read the workspace.
	rec = doReq(t, h, http.MethodGet, "/api/v1/workspaces/"+wsID.String(), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("viewer read workspace status = %d, want 200\nraw: %s", rec.Code, rec.Body.String())
	}
}

func TestEnforcementOrgAdminCanCreateWorkspace(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	rbacSvc := NewService(NewRepository(pool))
	uid := seedITUser(t, ctx, pool)
	orgID := seedITOrg(t, ctx, pool)
	assignRoleDB(ctx, pool, uid, roleIDByName(ctx, pool, "org_admin"), "organization", &orgID)
	h := newEnforcementRouter(pool, rbacSvc, uid)

	// org_admin can create a workspace under their org.
	rec := doReq(t, h, http.MethodPost, "/api/v1/workspaces",
		map[string]any{"organization_id": orgID.String(), "name": "Admin WS", "slug": "admin-ws-" + uuid.NewString()[:8]})
	if rec.Code != http.StatusCreated {
		t.Fatalf("org_admin create workspace status = %d, want 201\nraw: %s", rec.Code, rec.Body.String())
	}
	// org_admin cannot create an organization (no create:organization).
	rec = doReq(t, h, http.MethodPost, "/api/v1/organizations",
		map[string]any{"name": "X", "slug": "x-" + uuid.NewString()[:8]})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("org_admin create org status = %d, want 403", rec.Code)
	}
}

func TestEnforcementWorkspaceMemberCanReadNotWrite(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	rbacSvc := NewService(NewRepository(pool))
	uid := seedITUser(t, ctx, pool)
	orgID := seedITOrg(t, ctx, pool)
	wsID := seedITWorkspace(t, ctx, pool, orgID)
	assignRoleDB(ctx, pool, uid, roleIDByName(ctx, pool, "workspace_member"), "workspace", &wsID)
	h := newEnforcementRouter(pool, rbacSvc, uid)

	// workspace_member can read the workspace.
	rec := doReq(t, h, http.MethodGet, "/api/v1/workspaces/"+wsID.String(), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("workspace_member read status = %d, want 200", rec.Code)
	}
	// workspace_member cannot update the workspace (no update:workspace).
	rec = doReq(t, h, http.MethodPatch, "/api/v1/workspaces/"+wsID.String(),
		map[string]any{"name": "Hacked"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("workspace_member update status = %d, want 403", rec.Code)
	}
}

func TestEnforcementNoRoleDenied(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	rbacSvc := NewService(NewRepository(pool))
	uid := seedITUser(t, ctx, pool) // no role assigned
	h := newEnforcementRouter(pool, rbacSvc, uid)

	rec := doReq(t, h, http.MethodPost, "/api/v1/organizations",
		map[string]any{"name": "X", "slug": "x-" + uuid.NewString()[:8]})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("no-role create org status = %d, want 403", rec.Code)
	}
}
