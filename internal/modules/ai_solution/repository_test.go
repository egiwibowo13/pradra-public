package ai_solution

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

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
		t.Skip("AIFORGE_DB_DSN not set; skipping ai_solution integration test")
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

func seedOrgAndWorkspace(t *testing.T, ctx context.Context, pool *db.Pool) uuid.UUID {
	t.Helper()
	orgID := uuid.New()
	orgSlug := "sol-it-org-" + orgID.String()[:8]
	if _, err := pool.Exec(ctx,
		`INSERT INTO organizations (id, name, slug, status) VALUES ($1, $2, $3, 'active')`,
		orgID, "Sol IT Org "+orgSlug, orgSlug); err != nil {
		t.Fatalf("seed org: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM organizations WHERE id = $1", orgID) })
	wsID := uuid.New()
	wsSlug := "sol-it-ws-" + wsID.String()[:8]
	if _, err := pool.Exec(ctx,
		`INSERT INTO workspaces (id, organization_id, name, slug, status) VALUES ($1, $2, $3, $4, 'active')`,
		wsID, orgID, "Sol IT WS "+wsSlug, wsSlug); err != nil {
		t.Fatalf("seed ws: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM workspaces WHERE id = $1", wsID) })
	return wsID
}

func uniqueName(prefix string) string { return prefix + "-" + uuid.NewString()[:8] }

func cleanupSolution(ctx context.Context, pool *db.Pool, id uuid.UUID) {
	if id == (uuid.UUID{}) {
		return
	}
	_, _ = pool.Exec(ctx, "DELETE FROM ai_solutions WHERE id = $1", id)
}

func TestRepoCreateGet(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	wsID := seedOrgAndWorkspace(t, ctx, pool)
	name := uniqueName("Asset Intel")

	s, err := r.Create(ctx, CreateInput{
		WorkspaceID: wsID, Name: name, Description: "reduce downtime",
		BusinessDomain: "manufacturing", Metadata: map[string]any{"kpi": "downtime"},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { cleanupSolution(ctx, pool, s.ID) })
	if s.Status != StatusDraft {
		t.Errorf("status = %q, want draft", s.Status)
	}
	if s.Metadata["kpi"] != "downtime" {
		t.Errorf("metadata.kpi = %v", s.Metadata["kpi"])
	}

	got, err := r.GetByID(ctx, s.ID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if got.Name != name {
		t.Errorf("name = %q, want %q", got.Name, name)
	}
}

func TestRepoCreateWorkspaceNotFound(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	_, err := r.Create(ctx, CreateInput{WorkspaceID: uuid.New(), Name: uniqueName("X")})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("expected not-found for missing workspace, got %v", err)
	}
}

func TestRepoCreateNameConflict(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	wsID := seedOrgAndWorkspace(t, ctx, pool)
	name := uniqueName("dup")
	s, err := r.Create(ctx, CreateInput{WorkspaceID: wsID, Name: name})
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	t.Cleanup(func() { cleanupSolution(ctx, pool, s.ID) })
	_, err = r.Create(ctx, CreateInput{WorkspaceID: wsID, Name: name})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("expected conflict, got %v", err)
	}
}

func TestRepoListByWorkspace(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	wsA := seedOrgAndWorkspace(t, ctx, pool)
	wsB := seedOrgAndWorkspace(t, ctx, pool)
	var ids []uuid.UUID
	for i := 0; i < 2; i++ {
		s, err := r.Create(ctx, CreateInput{WorkspaceID: wsA, Name: uniqueName("a")})
		if err != nil {
			t.Fatalf("create A: %v", err)
		}
		ids = append(ids, s.ID)
	}
	sB, err := r.Create(ctx, CreateInput{WorkspaceID: wsB, Name: uniqueName("b")})
	if err != nil {
		t.Fatalf("create B: %v", err)
	}
	ids = append(ids, sB.ID)
	t.Cleanup(func() {
		for _, id := range ids {
			cleanupSolution(ctx, pool, id)
		}
	})
	sols, total, err := r.List(ctx, ListParams{WorkspaceID: wsA, Page: 1, PageSize: 100})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if total != 2 || len(sols) != 2 {
		t.Errorf("wsA: total=%d len=%d, want 2/2", total, len(sols))
	}
	for _, s := range sols {
		if s.WorkspaceID != wsA {
			t.Errorf("isolation leak: solution belongs to %v", s.WorkspaceID)
		}
	}
}

func TestRepoLifecycleAndDelete(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	wsID := seedOrgAndWorkspace(t, ctx, pool)
	s, err := r.Create(ctx, CreateInput{WorkspaceID: wsID, Name: uniqueName("lc")})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(func() { cleanupSolution(ctx, pool, s.ID) })

	s, err = r.UpdateStatus(ctx, s.ID, StatusActive)
	if err != nil || s.Status != StatusActive {
		t.Fatalf("activate: %v status=%q", err, s.Status)
	}
	if err := r.Delete(ctx, s.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	_, err = r.GetByID(ctx, s.ID)
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("expected not-found after delete, got %v", err)
	}
}

// TestRepoSampleExcludedFromQuota proves is_sample solutions round-trip and are
// excluded from CountByOrg (P-018 D2), and that HasSample sees them.
func TestRepoSampleExcludedFromQuota(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	wsID := seedOrgAndWorkspace(t, ctx, pool)

	var orgID uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT organization_id FROM workspaces WHERE id = $1`, wsID).Scan(&orgID); err != nil {
		t.Fatalf("resolve org: %v", err)
	}

	has, err := r.HasSample(ctx, wsID)
	if err != nil {
		t.Fatalf("HasSample: %v", err)
	}
	if has {
		t.Fatalf("HasSample = true before any sample seeded")
	}

	sample, err := r.Create(ctx, CreateInput{WorkspaceID: wsID, Name: uniqueName("Sample Sol"), IsSample: true})
	if err != nil {
		t.Fatalf("create sample: %v", err)
	}
	t.Cleanup(func() { cleanupSolution(ctx, pool, sample.ID) })
	if !sample.IsSample {
		t.Fatalf("created solution IsSample = false, want true")
	}

	own, err := r.Create(ctx, CreateInput{WorkspaceID: wsID, Name: uniqueName("Own Sol")})
	if err != nil {
		t.Fatalf("create own: %v", err)
	}
	t.Cleanup(func() { cleanupSolution(ctx, pool, own.ID) })

	n, err := r.CountByOrg(ctx, orgID)
	if err != nil {
		t.Fatalf("CountByOrg: %v", err)
	}
	if n != 1 {
		t.Fatalf("CountByOrg = %d, want 1 (sample excluded)", n)
	}
	has, err = r.HasSample(ctx, wsID)
	if err != nil {
		t.Fatalf("HasSample: %v", err)
	}
	if !has {
		t.Fatalf("HasSample = false after seeding a sample")
	}
}
