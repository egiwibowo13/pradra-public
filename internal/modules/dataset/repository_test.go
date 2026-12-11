package dataset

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
		t.Skip("AIFORGE_DB_DSN not set; skipping dataset integration test")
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

// seedWorkspace creates an org+workspace and registers cleanup. Returns wsID.
func seedWorkspace(t *testing.T, ctx context.Context, pool *db.Pool) uuid.UUID {
	t.Helper()
	orgID := uuid.New()
	orgSlug := "ds-it-org-" + orgID.String()[:8]
	if _, err := pool.Exec(ctx,
		`INSERT INTO organizations (id, name, slug, status) VALUES ($1, $2, $3, 'active')`,
		orgID, "DS IT Org "+orgSlug, orgSlug); err != nil {
		t.Fatalf("seed org: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM organizations WHERE id = $1", orgID) })
	wsID := uuid.New()
	wsSlug := "ds-it-ws-" + wsID.String()[:8]
	if _, err := pool.Exec(ctx,
		`INSERT INTO workspaces (id, organization_id, name, slug, status) VALUES ($1, $2, $3, $4, 'active')`,
		wsID, orgID, "DS IT WS "+wsSlug, wsSlug); err != nil {
		t.Fatalf("seed ws: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM workspaces WHERE id = $1", wsID) })
	return wsID
}

func uniqueName(prefix string) string { return prefix + "-" + uuid.NewString()[:8] }

func cleanupDataset(ctx context.Context, pool *db.Pool, id uuid.UUID) {
	if id == (uuid.UUID{}) {
		return
	}
	_, _ = pool.Exec(ctx, "DELETE FROM datasets WHERE id = $1", id)
}

func TestRepoCreateGet(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	wsID := seedWorkspace(t, ctx, pool)
	name := uniqueName("Tel")

	d, err := r.Create(ctx, UploadInput{
		WorkspaceID: wsID, Name: name, Source: SourceUpload, Format: "csv",
		StorageKey: "staging/x/source.csv", SizeBytes: 42,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { cleanupDataset(ctx, pool, d.ID) })
	if d.Status != StatusUploaded {
		t.Errorf("status = %q, want uploaded", d.Status)
	}
	if d.StorageKey != "staging/x/source.csv" {
		t.Errorf("storage_key = %q", d.StorageKey)
	}

	got, err := r.GetByID(ctx, d.ID)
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
	_, err := r.Create(ctx, UploadInput{WorkspaceID: uuid.New(), Name: uniqueName("X"), Source: SourceUpload})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("expected not-found for missing workspace, got %v", err)
	}
}

func TestRepoCreateNameConflict(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	wsID := seedWorkspace(t, ctx, pool)
	name := uniqueName("dup")
	d, err := r.Create(ctx, UploadInput{WorkspaceID: wsID, Name: name, Source: SourceUpload})
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	t.Cleanup(func() { cleanupDataset(ctx, pool, d.ID) })
	_, err = r.Create(ctx, UploadInput{WorkspaceID: wsID, Name: name, Source: SourceUpload})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("expected conflict, got %v", err)
	}
}

func TestRepoListByWorkspace(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	wsA := seedWorkspace(t, ctx, pool)
	wsB := seedWorkspace(t, ctx, pool)
	var ids []uuid.UUID
	for i := 0; i < 2; i++ {
		d, err := r.Create(ctx, UploadInput{WorkspaceID: wsA, Name: uniqueName("a"), Source: SourceUpload})
		if err != nil {
			t.Fatalf("create A: %v", err)
		}
		ids = append(ids, d.ID)
	}
	dB, err := r.Create(ctx, UploadInput{WorkspaceID: wsB, Name: uniqueName("b"), Source: SourceUpload})
	if err != nil {
		t.Fatalf("create B: %v", err)
	}
	ids = append(ids, dB.ID)
	t.Cleanup(func() {
		for _, id := range ids {
			cleanupDataset(ctx, pool, id)
		}
	})
	ds, total, err := r.List(ctx, ListParams{WorkspaceID: wsA, Page: 1, PageSize: 100})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if total != 2 || len(ds) != 2 {
		t.Errorf("wsA: total=%d len=%d, want 2/2", total, len(ds))
	}
	for _, d := range ds {
		if d.WorkspaceID != wsA {
			t.Errorf("isolation leak: dataset belongs to %v", d.WorkspaceID)
		}
	}
}

func TestRepoUpdateStatusAndDelete(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	wsID := seedWorkspace(t, ctx, pool)
	d, err := r.Create(ctx, UploadInput{WorkspaceID: wsID, Name: uniqueName("lc"), Source: SourceUpload})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(func() { cleanupDataset(ctx, pool, d.ID) })

	d, err = r.UpdateStatus(ctx, d.ID, StatusValidated)
	if err != nil || d.Status != StatusValidated {
		t.Fatalf("update status: %v status=%q", err, d.Status)
	}
	if err := r.Delete(ctx, d.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	_, err = r.GetByID(ctx, d.ID)
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("expected not-found after delete, got %v", err)
	}
}

func TestRepoUpdateProfile(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	wsID := seedWorkspace(t, ctx, pool)
	d, err := r.Create(ctx, UploadInput{WorkspaceID: wsID, Name: uniqueName("pf"), Source: SourceUpload})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(func() { cleanupDataset(ctx, pool, d.ID) })

	updated, err := r.UpdateProfile(ctx, d.ID, ProfileUpdate{
		Status:         StatusValidated,
		SchemaSnapshot: []Column{{Name: "a", Type: "number"}, {Name: "b", Type: "string"}},
		Statistics:     map[string]any{"row_count": float64(2)},
		Validation:     map[string]any{"passed": true},
		RowCount:       2,
	})
	if err != nil {
		t.Fatalf("UpdateProfile: %v", err)
	}
	if updated.Status != StatusValidated || updated.RowCount != 2 {
		t.Errorf("updated = status=%q rows=%d", updated.Status, updated.RowCount)
	}
	if len(updated.SchemaSnapshot) != 2 || updated.SchemaSnapshot[0].Type != "number" {
		t.Errorf("schema snapshot round-trip failed: %+v", updated.SchemaSnapshot)
	}
	if updated.Statistics["row_count"] == nil {
		t.Errorf("statistics round-trip failed: %+v", updated.Statistics)
	}
	if updated.Validation["passed"] != true {
		t.Errorf("validation round-trip failed: %+v", updated.Validation)
	}
}
