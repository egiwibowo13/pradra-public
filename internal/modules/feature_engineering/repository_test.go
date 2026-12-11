package feature_engineering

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
		t.Skip("AIFORGE_DB_DSN not set; skipping feature_engineering integration test")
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

// seedDatasetWithVersion creates an org, workspace, dataset, and a frozen
// version, returning the dataset id and version id. Cleanup is registered.
func seedDatasetWithVersion(t *testing.T, ctx context.Context, pool *db.Pool) (uuid.UUID, uuid.UUID) {
	t.Helper()
	orgID := uuid.New()
	orgSlug := "fe-it-org-" + orgID.String()[:8]
	if _, err := pool.Exec(ctx,
		`INSERT INTO organizations (id, name, slug, status) VALUES ($1, $2, $3, 'active')`,
		orgID, "FE IT Org "+orgSlug, orgSlug); err != nil {
		t.Fatalf("seed org: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM organizations WHERE id = $1", orgID) })
	wsID := uuid.New()
	wsSlug := "fe-it-ws-" + wsID.String()[:8]
	if _, err := pool.Exec(ctx,
		`INSERT INTO workspaces (id, organization_id, name, slug, status) VALUES ($1, $2, $3, $4, 'active')`,
		wsID, orgID, "FE IT WS "+wsSlug, wsSlug); err != nil {
		t.Fatalf("seed ws: %v", err)
	}
	dsID := uuid.New()
	if _, err := pool.Exec(ctx,
		`INSERT INTO datasets (id, workspace_id, name, source, status, storage_key, row_count) VALUES ($1, $2, $3, 'upload', 'validated', $4, 2)`,
		dsID, wsID, "fe-ds-"+dsID.String()[:8], "staging/x.csv"); err != nil {
		t.Fatalf("seed dataset: %v", err)
	}
	// Disable the version immutability delete trigger for cleanup.
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, "ALTER TABLE dataset_versions DISABLE TRIGGER trg_dataset_versions_no_delete")
		_, _ = pool.Exec(ctx, "DELETE FROM datasets WHERE id = $1", dsID)
		_, _ = pool.Exec(ctx, "ALTER TABLE dataset_versions ENABLE TRIGGER trg_dataset_versions_no_delete")
	})
	vID := uuid.New()
	if _, err := pool.Exec(ctx,
		`INSERT INTO dataset_versions (id, dataset_id, version_number, storage_key, row_count) VALUES ($1, $2, 1, $3, 2)`,
		vID, dsID, "versions/x/v1/source.csv"); err != nil {
		t.Fatalf("seed version: %v", err)
	}
	return dsID, vID
}

func uniqueFSName(prefix string) string { return prefix + "-" + uuid.NewString()[:8] }

func cleanupFeatureSet(ctx context.Context, pool *db.Pool, id uuid.UUID) {
	if id == (uuid.UUID{}) {
		return
	}
	_, _ = pool.Exec(ctx, "DELETE FROM feature_sets WHERE id = $1", id)
}

func TestRepoCreateGet(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	_, vID := seedDatasetWithVersion(t, ctx, pool)
	name := uniqueFSName("fs")
	fs, err := r.Create(ctx, CreateInput{
		DatasetVersionID: vID, Name: name,
		Features:     []Feature{{Column: "a", Name: "a", Role: "numerical", Encoding: EncodingNone, Scaling: ScalingStandard}},
		TargetColumn: "b", ProblemType: ProblemRegression,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { cleanupFeatureSet(ctx, pool, fs.ID) })
	if fs.Status != StatusDraft {
		t.Errorf("status = %q", fs.Status)
	}
	if len(fs.Features) != 1 {
		t.Errorf("features len = %d", len(fs.Features))
	}
	got, err := r.GetByID(ctx, fs.ID)
	if err != nil || got.Name != name {
		t.Fatalf("GetByID: %v got=%+v", err, got)
	}
}

func TestRepoCreateVersionNotFound(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	_, err := r.Create(ctx, CreateInput{DatasetVersionID: uuid.New(), Name: uniqueFSName("x")})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("expected not-found for missing version, got %v", err)
	}
}

func TestRepoCreateNameConflict(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	_, vID := seedDatasetWithVersion(t, ctx, pool)
	name := uniqueFSName("dup")
	fs, err := r.Create(ctx, CreateInput{DatasetVersionID: vID, Name: name})
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	t.Cleanup(func() { cleanupFeatureSet(ctx, pool, fs.ID) })
	_, err = r.Create(ctx, CreateInput{DatasetVersionID: vID, Name: name})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("expected conflict, got %v", err)
	}
}

func TestRepoListByDataset(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	dsID, vID := seedDatasetWithVersion(t, ctx, pool)
	var ids []uuid.UUID
	for i := 0; i < 2; i++ {
		fs, err := r.Create(ctx, CreateInput{DatasetVersionID: vID, Name: uniqueFSName("a")})
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		ids = append(ids, fs.ID)
	}
	t.Cleanup(func() {
		for _, id := range ids {
			cleanupFeatureSet(ctx, pool, id)
		}
	})
	fss, total, err := r.List(ctx, ListParams{DatasetID: dsID, Page: 1, PageSize: 100})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if total != 2 || len(fss) != 2 {
		t.Fatalf("total=%d len=%d, want 2/2", total, len(fss))
	}
	for _, fs := range fss {
		if fs.DatasetVersionID != vID {
			t.Errorf("isolation leak: feature set belongs to %v", fs.DatasetVersionID)
		}
	}
}

func TestRepoUpdateAndDelete(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	_, vID := seedDatasetWithVersion(t, ctx, pool)
	fs, err := r.Create(ctx, CreateInput{DatasetVersionID: vID, Name: uniqueFSName("u")})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(func() { cleanupFeatureSet(ctx, pool, fs.ID) })
	newName := uniqueFSName("u2")
	updated, err := r.Update(ctx, fs.ID, UpdateInput{Name: &newName})
	if err != nil || updated.Name != newName {
		t.Fatalf("update: %v name=%q", err, updated.Name)
	}
	if err := r.Delete(ctx, fs.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	_, err = r.GetByID(ctx, fs.ID)
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("expected not-found after delete, got %v", err)
	}
}
