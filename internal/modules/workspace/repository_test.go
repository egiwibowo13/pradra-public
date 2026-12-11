package workspace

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
		t.Skip("AIFORGE_DB_DSN not set; skipping workspace integration test")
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

// seedOrg inserts a fresh organization and returns its id, with cleanup.
func seedOrg(t *testing.T, ctx context.Context, pool *db.Pool) uuid.UUID {
	t.Helper()
	id := uuid.New()
	slug := "ws-it-org-" + id.String()[:8]
	if _, err := pool.Exec(ctx,
		`INSERT INTO organizations (id, name, slug, status) VALUES ($1, $2, $3, 'active')`,
		id, "WS Test Org "+slug, slug); err != nil {
		t.Fatalf("seed org: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM organizations WHERE id = $1", id) })
	return id
}

// seedUser inserts a fresh user and returns its id, with cleanup.
func seedUser(t *testing.T, ctx context.Context, pool *db.Pool) uuid.UUID {
	t.Helper()
	id := uuid.New()
	email := "ws-it-" + id.String()[:8] + "@example.com"
	if _, err := pool.Exec(ctx,
		`INSERT INTO users (id, email, display_name) VALUES ($1, $2, 'WS Test User')`,
		id, email); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM users WHERE id = $1", id) })
	return id
}

func uniqueSlug(prefix string) string {
	return prefix + "-" + uuid.NewString()[:8]
}

func cleanupWorkspace(ctx context.Context, pool *db.Pool, id uuid.UUID) {
	if id == (uuid.UUID{}) {
		return
	}
	_, _ = pool.Exec(ctx, "DELETE FROM workspace_members WHERE workspace_id = $1", id)
	_, _ = pool.Exec(ctx, "DELETE FROM workspaces WHERE id = $1", id)
}

func TestRepoCreateGet(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	orgID := seedOrg(t, ctx, pool)
	slug := uniqueSlug("ws")

	w, err := r.CreateWorkspace(ctx, CreateWorkspaceInput{
		OrganizationID: orgID, Name: "Asset Intel", Slug: slug,
		Config: map[string]any{"color": "blue"},
	})
	if err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}
	t.Cleanup(func() { cleanupWorkspace(ctx, pool, w.ID) })

	if w.Status != StatusActive {
		t.Errorf("status = %q, want active", w.Status)
	}
	if w.Config["color"] != "blue" {
		t.Errorf("config.color = %v, want blue", w.Config["color"])
	}

	got, err := r.GetWorkspace(ctx, w.ID)
	if err != nil {
		t.Fatalf("GetWorkspace: %v", err)
	}
	if got.Slug != slug {
		t.Errorf("slug = %q, want %q", got.Slug, slug)
	}
}

func TestRepoCreateOrgNotFound(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	_, err := r.CreateWorkspace(ctx, CreateWorkspaceInput{
		OrganizationID: uuid.New(), Name: "X", Slug: uniqueSlug("ws"),
	})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("expected not-found for missing org, got %v", err)
	}
}

func TestRepoCreateSlugConflictPerOrg(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	orgID := seedOrg(t, ctx, pool)
	slug := uniqueSlug("dup")

	w, err := r.CreateWorkspace(ctx, CreateWorkspaceInput{OrganizationID: orgID, Name: "A", Slug: slug})
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	t.Cleanup(func() { cleanupWorkspace(ctx, pool, w.ID) })

	_, err = r.CreateWorkspace(ctx, CreateWorkspaceInput{OrganizationID: orgID, Name: "B", Slug: slug})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("expected conflict, got %v", err)
	}
}

func TestRepoListIsolationByOrg(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	orgA := seedOrg(t, ctx, pool)
	orgB := seedOrg(t, ctx, pool)

	var ids []uuid.UUID
	for i := 0; i < 2; i++ {
		w, err := r.CreateWorkspace(ctx, CreateWorkspaceInput{
			OrganizationID: orgA, Name: "A", Slug: uniqueSlug("a"),
		})
		if err != nil {
			t.Fatalf("create A: %v", err)
		}
		ids = append(ids, w.ID)
	}
	wB, err := r.CreateWorkspace(ctx, CreateWorkspaceInput{
		OrganizationID: orgB, Name: "B", Slug: uniqueSlug("b"),
	})
	if err != nil {
		t.Fatalf("create B: %v", err)
	}
	ids = append(ids, wB.ID)
	t.Cleanup(func() {
		for _, id := range ids {
			cleanupWorkspace(ctx, pool, id)
		}
	})

	wss, total, err := r.ListWorkspaces(ctx, ListParams{OrganizationID: orgA, Page: 1, PageSize: 100})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if total != 2 || len(wss) != 2 {
		t.Errorf("orgA: total=%d len=%d, want 2/2", total, len(wss))
	}
	for _, w := range wss {
		if w.OrganizationID != orgA {
			t.Errorf("isolation leak: got workspace from org %v in orgA list", w.OrganizationID)
		}
	}
}

func TestRepoLifecycleAndDelete(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	orgID := seedOrg(t, ctx, pool)
	w, err := r.CreateWorkspace(ctx, CreateWorkspaceInput{OrganizationID: orgID, Name: "A", Slug: uniqueSlug("lc")})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(func() { cleanupWorkspace(ctx, pool, w.ID) })

	w, err = r.UpdateWorkspaceStatus(ctx, w.ID, StatusArchived)
	if err != nil || w.Status != StatusArchived {
		t.Fatalf("archive: %v status=%q", err, w.Status)
	}
	w, err = r.UpdateWorkspaceStatus(ctx, w.ID, StatusActive)
	if err != nil || w.Status != StatusActive {
		t.Fatalf("restore: %v status=%q", err, w.Status)
	}
	if err := r.DeleteWorkspace(ctx, w.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	_, err = r.GetWorkspace(ctx, w.ID)
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("expected not-found after delete, got %v", err)
	}
}

func TestRepoMembership(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	orgID := seedOrg(t, ctx, pool)
	uid := seedUser(t, ctx, pool)
	w, err := r.CreateWorkspace(ctx, CreateWorkspaceInput{OrganizationID: orgID, Name: "A", Slug: uniqueSlug("m")})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(func() { cleanupWorkspace(ctx, pool, w.ID) })

	m, err := r.AddMember(ctx, AddMemberInput{WorkspaceID: w.ID, UserID: uid})
	if err != nil {
		t.Fatalf("AddMember: %v", err)
	}
	if m.Status != MemberActive {
		t.Errorf("status = %q, want active", m.Status)
	}

	// duplicate -> conflict
	_, err = r.AddMember(ctx, AddMemberInput{WorkspaceID: w.ID, UserID: uid})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("expected conflict on duplicate member, got %v", err)
	}

	// list
	members, err := r.ListMembers(ctx, w.ID)
	if err != nil {
		t.Fatalf("ListMembers: %v", err)
	}
	if len(members) != 1 {
		t.Errorf("members = %d, want 1", len(members))
	}

	// remove
	if err := r.RemoveMember(ctx, w.ID, uid); err != nil {
		t.Fatalf("RemoveMember: %v", err)
	}
	members, _ = r.ListMembers(ctx, w.ID)
	if len(members) != 0 {
		t.Errorf("members after remove = %d, want 0", len(members))
	}
}
