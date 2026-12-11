package dataset

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/db"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// deleteDatasetWithVersions removes a dataset and its versions, temporarily
// disabling the immutability trigger so the DELETE can proceed. Tests run
// sequentially within a package, so the brief disable/enable window is safe.
func deleteDatasetWithVersions(ctx context.Context, pool *db.Pool, id uuid.UUID) {
	_, _ = pool.Exec(ctx, "ALTER TABLE dataset_versions DISABLE TRIGGER trg_dataset_versions_no_delete")
	_, _ = pool.Exec(ctx, "DELETE FROM datasets WHERE id = $1", id)
	_, _ = pool.Exec(ctx, "ALTER TABLE dataset_versions ENABLE TRIGGER trg_dataset_versions_no_delete")
}

func TestVersionRepoCreateAndGet(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	dr := NewRepository(pool)
	vr := NewVersionRepository(pool)
	wsID := seedWorkspace(t, ctx, pool)
	d, err := dr.Create(ctx, UploadInput{WorkspaceID: wsID, Name: uniqueName("ver"), Source: SourceUpload, StorageKey: "staging/x.csv", SizeBytes: 10})
	if err != nil {
		t.Fatalf("create dataset: %v", err)
	}
	t.Cleanup(func() { deleteDatasetWithVersions(ctx, pool, d.ID) })

	v, err := vr.Create(ctx, versionCreateInput{
		DatasetID: d.ID, VersionNumber: 1, StorageKey: "versions/x/v1/source.csv",
		SchemaSnapshot: []Column{{Name: "a", Type: "number"}}, RowCount: 2, SizeBytes: 10,
	})
	if err != nil {
		t.Fatalf("Create version: %v", err)
	}

	if v.VersionNumber != 1 {
		t.Errorf("version number = %d", v.VersionNumber)
	}
	got, err := vr.GetByID(ctx, v.ID)
	if err != nil || got.VersionNumber != 1 {
		t.Fatalf("GetByID: %v got=%+v", err, got)
	}
	got2, err := vr.GetByVersion(ctx, d.ID, 1)
	if err != nil {
		t.Fatalf("GetByVersion: %v", err)
	}
	if got2.ID != v.ID {
		t.Errorf("GetByVersion returned wrong id")
	}
}

func TestVersionRepoListAndCount(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	dr := NewRepository(pool)
	vr := NewVersionRepository(pool)
	wsID := seedWorkspace(t, ctx, pool)
	d, err := dr.Create(ctx, UploadInput{WorkspaceID: wsID, Name: uniqueName("vl"), Source: SourceUpload, StorageKey: "staging/y.csv"})
	if err != nil {
		t.Fatalf("create dataset: %v", err)
	}
	t.Cleanup(func() { deleteDatasetWithVersions(ctx, pool, d.ID) })
	for i := 1; i <= 3; i++ {
		if _, err := vr.Create(ctx, versionCreateInput{DatasetID: d.ID, VersionNumber: i, StorageKey: "versions/y/v/x.csv"}); err != nil {
			t.Fatalf("create v%d: %v", i, err)
		}
	}
	count, err := vr.CountByDataset(ctx, d.ID)
	if err != nil || count != 3 {
		t.Fatalf("count = %d err=%v, want 3", count, err)
	}
	vs, total, err := vr.List(ctx, VersionListParams{DatasetID: d.ID, Page: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if total != 3 || len(vs) != 3 {
		t.Fatalf("total=%d len=%d, want 3/3", total, len(vs))
	}
	if vs[0].VersionNumber != 3 {
		t.Errorf("first = %d, want 3 (newest first)", vs[0].VersionNumber)
	}
}

func TestVersionRepoDuplicateNumberConflict(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	dr := NewRepository(pool)
	vr := NewVersionRepository(pool)
	wsID := seedWorkspace(t, ctx, pool)
	d, err := dr.Create(ctx, UploadInput{WorkspaceID: wsID, Name: uniqueName("vd"), Source: SourceUpload, StorageKey: "staging/z.csv"})
	if err != nil {
		t.Fatalf("create dataset: %v", err)
	}
	t.Cleanup(func() { deleteDatasetWithVersions(ctx, pool, d.ID) })
	if _, err := vr.Create(ctx, versionCreateInput{DatasetID: d.ID, VersionNumber: 1, StorageKey: "versions/z/v1/x.csv"}); err != nil {
		t.Fatalf("first: %v", err)
	}
	_, err = vr.Create(ctx, versionCreateInput{DatasetID: d.ID, VersionNumber: 1, StorageKey: "versions/z/v1b/x.csv"})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("expected conflict, got %v", err)
	}
}

func TestVersionRepoImmutability(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	dr := NewRepository(pool)
	vr := NewVersionRepository(pool)
	wsID := seedWorkspace(t, ctx, pool)
	d, err := dr.Create(ctx, UploadInput{WorkspaceID: wsID, Name: uniqueName("vi"), Source: SourceUpload, StorageKey: "staging/i.csv"})
	if err != nil {
		t.Fatalf("create dataset: %v", err)
	}
	t.Cleanup(func() { deleteDatasetWithVersions(ctx, pool, d.ID) })
	v, err := vr.Create(ctx, versionCreateInput{DatasetID: d.ID, VersionNumber: 1, StorageKey: "versions/i/v1/x.csv"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	// UPDATE must be blocked by the immutability trigger.
	if _, err := pool.Exec(ctx, "UPDATE dataset_versions SET row_count = 999 WHERE id = $1", v.ID); err == nil {
		t.Fatalf("expected UPDATE to be blocked by immutability trigger")
	}
	// DELETE must be blocked by the immutability trigger.
	if _, err := pool.Exec(ctx, "DELETE FROM dataset_versions WHERE id = $1", v.ID); err == nil {
		t.Fatalf("expected DELETE to be blocked by immutability trigger")
	}
	// The version must still be present.
	got, err := vr.GetByID(ctx, v.ID)
	if err != nil || got == nil {
		t.Fatalf("version should still exist after blocked mutations: %v", err)
	}
}
