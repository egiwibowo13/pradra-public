package capability_binding

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	"github.com/aiforge/aiforge/internal/modules/ai_solution"
	"github.com/aiforge/aiforge/internal/pkg/db"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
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
		t.Skip("AIFORGE_DB_DSN not set; skipping capability_binding integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	pool, err := db.New(ctx, d)
	if err != nil {
		t.Fatalf("db.New: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool, ctx
}

// seedCapability creates org + workspace + solution + capability and returns
// the capability id.
func seedCapability(t *testing.T, ctx context.Context, pool *db.Pool) uuid.UUID {
	t.Helper()
	orgID := uuid.New()
	if _, err := pool.Exec(ctx,
		`INSERT INTO organizations (id, name, slug, status) VALUES ($1, $2, $3, 'active')`,
		orgID, "Bind IT Org", "bind-it-org-"+orgID.String()[:8]); err != nil {
		t.Fatalf("seed org: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM organizations WHERE id = $1", orgID) })
	wsID := uuid.New()
	if _, err := pool.Exec(ctx,
		`INSERT INTO workspaces (id, organization_id, name, slug, status) VALUES ($1, $2, $3, $4, 'active')`,
		wsID, orgID, "Bind IT WS", "bind-it-ws-"+wsID.String()[:8]); err != nil {
		t.Fatalf("seed ws: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM workspaces WHERE id = $1", wsID) })
	solRepo := ai_solution.NewRepository(pool)
	sol, err := solRepo.Create(ctx, ai_solution.CreateInput{WorkspaceID: wsID, Name: "bind-it-sol-" + uuid.NewString()[:8]})
	if err != nil {
		t.Fatalf("seed solution: %v", err)
	}
	capRepo := ai_capability.NewRepository(pool)
	c, err := capRepo.Create(ctx, ai_capability.CreateInput{SolutionID: sol.ID, Name: "bind-it-cap-" + uuid.NewString()[:8], Type: ai_capability.TypeClassification})
	if err != nil {
		t.Fatalf("seed capability: %v", err)
	}
	return c.ID
}

func cleanupBindings(ctx context.Context, pool *db.Pool, capID uuid.UUID) {
	if capID == (uuid.UUID{}) {
		return
	}
	_, _ = pool.Exec(ctx, "DELETE FROM capability_bindings WHERE capability_id = $1", capID)
}

func TestRepoSetActiveOnlyOneActive(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	capID := seedCapability(t, ctx, pool)
	t.Cleanup(func() { cleanupBindings(ctx, pool, capID) })
	m1, m2 := uuid.New(), uuid.New()

	b1, err := r.SetActive(ctx, SetActiveInput{CapabilityID: capID, ModelVersionID: m1, Note: "v1"})
	if err != nil {
		t.Fatalf("SetActive m1: %v", err)
	}
	if !b1.Active {
		t.Error("m1 binding should be active")
	}

	b2, err := r.SetActive(ctx, SetActiveInput{CapabilityID: capID, ModelVersionID: m2})
	if err != nil {
		t.Fatalf("SetActive m2: %v", err)
	}
	if !b2.Active {
		t.Error("m2 binding should be active")
	}

	// only one active in DB
	active, err := r.GetActive(ctx, capID)
	if err != nil || active.ModelVersionID != m2 {
		t.Fatalf("active should be m2, got %+v err=%v", active, err)
	}

	// reactivate m1 → version bumped
	b1b, err := r.SetActive(ctx, SetActiveInput{CapabilityID: capID, ModelVersionID: m1, Note: "v1-back"})
	if err != nil {
		t.Fatalf("SetActive m1 again: %v", err)
	}
	if b1b.Version != 2 {
		t.Errorf("reactivated version = %d, want 2", b1b.Version)
	}
	if b1b.Note != "v1-back" {
		t.Errorf("note = %q", b1b.Note)
	}

	// history has exactly 2 distinct bindings
	hist, err := r.ListByCapability(ctx, capID)
	if err != nil {
		t.Fatalf("ListHistory: %v", err)
	}
	if len(hist) != 2 {
		t.Errorf("history len = %d, want 2", len(hist))
	}
}

func TestRepoGetActiveNotFound(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	capID := seedCapability(t, ctx, pool)
	t.Cleanup(func() { cleanupBindings(ctx, pool, capID) })
	_, err := r.GetActive(ctx, capID)
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("expected not-found, got %v", err)
	}
}

func TestRepoSetActiveCapabilityNotFound(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	// random capability id that doesn't exist → FK violation on insert
	_, err := r.SetActive(ctx, SetActiveInput{CapabilityID: uuid.New(), ModelVersionID: uuid.New()})
	if err == nil {
		t.Fatal("expected error for missing capability (FK violation)")
	}
}

// TestCombinedRouting verifies that ai_capability's /capabilities/{id} routes
// and capability_binding's /capabilities/{id}/bindings routes coexist on the
// same /api/v1 router (both mount r.Route("/capabilities", ...)).
func TestCombinedRouting(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	capID := seedCapability(t, ctx, pool)
	t.Cleanup(func() { cleanupBindings(ctx, pool, capID) })

	capSvc := ai_capability.NewService(ai_capability.NewRepository(pool))
	bindSvc := NewService(NewRepository(pool))
	r := chi.NewRouter()
	r.Route("/api/v1", func(r chi.Router) {
		ai_capability.MountRoutes(r, capSvc)
		MountRoutes(r, bindSvc)
	})

	// ai_capability route: GET /capabilities/{id}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/capabilities/"+capID.String(), nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /capabilities/{id} status = %d, want 200 (chi must merge /capabilities mounts)\nraw: %s", rec.Code, rec.Body.String())
	}

	// capability_binding route: POST /capabilities/{id}/bindings
	body := []byte(`{"model_version_id":"` + uuid.New().String() + `"}`)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/capabilities/"+capID.String()+"/bindings", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /capabilities/{id}/bindings status = %d, want 200 (chi must merge /capabilities mounts)\nraw: %s", rec.Code, rec.Body.String())
	}
}
