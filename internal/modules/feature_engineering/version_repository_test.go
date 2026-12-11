package feature_engineering

import (
	"testing"
	"time"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

func TestFSVersionRepoCreateAndGet(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	fr := NewRepository(pool)
	vr := NewVersionRepository(pool)
	_, dvID := seedDatasetWithVersion(t, ctx, pool)
	fs, err := fr.Create(ctx, CreateInput{DatasetVersionID: dvID, Name: uniqueFSName("fv")})
	if err != nil {
		t.Fatalf("create feature set: %v", err)
	}
	t.Cleanup(func() {
		// disable immutability trigger for cleanup, then delete feature set
		// (cascades to versions)
		_, _ = pool.Exec(ctx, "ALTER TABLE feature_set_versions DISABLE TRIGGER trg_feature_set_versions_no_delete")
		cleanupFeatureSet(ctx, pool, fs.ID)
		_, _ = pool.Exec(ctx, "ALTER TABLE feature_set_versions ENABLE TRIGGER trg_feature_set_versions_no_delete")
	})

	v, err := vr.Create(ctx, fsVersionCreateInput{
		FeatureSetID: fs.ID, VersionNumber: 1, DatasetVersionID: dvID,
		StorageKey: "feature-sets/x/v1/features.csv", RowCount: 2, SizeBytes: 10,
		ConfigSnapshot: map[string]any{"name": fs.Name},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if v.VersionNumber != 1 {
		t.Errorf("version number = %d", v.VersionNumber)
	}
	got, err := vr.GetByID(ctx, v.ID)
	if err != nil || got.ID != v.ID {
		t.Fatalf("GetByID: %v", err)
	}
	if got.ConfigSnapshot["name"] != fs.Name {
		t.Errorf("config snapshot round-trip failed: %+v", got.ConfigSnapshot)
	}
}

// The compiled transform program and the frozen reference_time must survive a
// round-trip through jsonb/timestamptz: they are what the training runtime
// replays at serving time (P-088).
func TestFSVersionRepoTransformProgramRoundTrip(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	fr := NewRepository(pool)
	vr := NewVersionRepository(pool)
	_, dvID := seedDatasetWithVersion(t, ctx, pool)
	fs, err := fr.Create(ctx, CreateInput{DatasetVersionID: dvID, Name: uniqueFSName("fv-transform")})
	if err != nil {
		t.Fatalf("create feature set: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, "ALTER TABLE feature_set_versions DISABLE TRIGGER trg_feature_set_versions_no_delete")
		cleanupFeatureSet(ctx, pool, fs.ID)
		_, _ = pool.Exec(ctx, "ALTER TABLE feature_set_versions ENABLE TRIGGER trg_feature_set_versions_no_delete")
	})

	refTime := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	def := &FeatureSet{Features: []Feature{
		{Name: "customer_age_days", Role: "numerical", Transform: "days_since(reference_time, signup_date)"},
	}}
	program, err := CompileProgram(def, refTime)
	if err != nil {
		t.Fatalf("CompileProgram: %v", err)
	}
	programMap, err := program.Map()
	if err != nil {
		t.Fatalf("program.Map: %v", err)
	}

	v, err := vr.Create(ctx, fsVersionCreateInput{
		FeatureSetID: fs.ID, VersionNumber: 1, DatasetVersionID: dvID,
		StorageKey: "feature-sets/x/v1/features.csv", RowCount: 1, SizeBytes: 10,
		ConfigSnapshot:   map[string]any{"name": fs.Name},
		TransformProgram: programMap, ReferenceTime: refTime,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	got, err := vr.GetByID(ctx, v.ID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if got.ReferenceTime == nil || !got.ReferenceTime.Equal(refTime) {
		t.Fatalf("reference_time = %v, want %v", got.ReferenceTime, refTime)
	}
	feats, ok := got.TransformProgram["features"].([]any)
	if !ok || len(feats) != 1 {
		t.Fatalf("transform_program features = %+v, want 1 entry", got.TransformProgram["features"])
	}
	first, _ := feats[0].(map[string]any)
	if first["name"] != "customer_age_days" {
		t.Errorf("derived feature name = %v", first["name"])
	}
	expr, _ := first["expr"].(map[string]any)
	if expr["type"] != "call" || expr["fn"] != "days_since" {
		t.Errorf("expr did not round-trip: %+v", expr)
	}
}

// A version frozen before P-088 (no transform program) reads back as an empty
// program, not a scan error — the column defaults to '{}'.
func TestFSVersionRepoEmptyTransformProgram(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	fr := NewRepository(pool)
	vr := NewVersionRepository(pool)
	_, dvID := seedDatasetWithVersion(t, ctx, pool)
	fs, err := fr.Create(ctx, CreateInput{DatasetVersionID: dvID, Name: uniqueFSName("fv-plain")})
	if err != nil {
		t.Fatalf("create feature set: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, "ALTER TABLE feature_set_versions DISABLE TRIGGER trg_feature_set_versions_no_delete")
		cleanupFeatureSet(ctx, pool, fs.ID)
		_, _ = pool.Exec(ctx, "ALTER TABLE feature_set_versions ENABLE TRIGGER trg_feature_set_versions_no_delete")
	})

	v, err := vr.Create(ctx, fsVersionCreateInput{
		FeatureSetID: fs.ID, VersionNumber: 1, DatasetVersionID: dvID,
		StorageKey: "feature-sets/x/v1/features.csv",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	got, err := vr.GetByID(ctx, v.ID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if len(got.TransformProgram) != 0 {
		t.Errorf("transform_program = %+v, want empty", got.TransformProgram)
	}
	if got.ReferenceTime != nil {
		t.Errorf("reference_time = %v, want nil", got.ReferenceTime)
	}
}

func TestFSVersionRepoListAndCount(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	fr := NewRepository(pool)
	vr := NewVersionRepository(pool)
	_, dvID := seedDatasetWithVersion(t, ctx, pool)
	fs, err := fr.Create(ctx, CreateInput{DatasetVersionID: dvID, Name: uniqueFSName("fv2")})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, "ALTER TABLE feature_set_versions DISABLE TRIGGER trg_feature_set_versions_no_delete")
		cleanupFeatureSet(ctx, pool, fs.ID)
		_, _ = pool.Exec(ctx, "ALTER TABLE feature_set_versions ENABLE TRIGGER trg_feature_set_versions_no_delete")
	})
	for i := 1; i <= 3; i++ {
		if _, err := vr.Create(ctx, fsVersionCreateInput{
			FeatureSetID: fs.ID, VersionNumber: i, DatasetVersionID: dvID,
			StorageKey: "feature-sets/x/v/features.csv",
		}); err != nil {
			t.Fatalf("create v%d: %v", i, err)
		}
	}
	count, err := vr.CountByFeatureSet(ctx, fs.ID)
	if err != nil || count != 3 {
		t.Fatalf("count = %d, want 3", count)
	}
	vs, total, err := vr.List(ctx, FeatureSetVersionListParams{FeatureSetID: fs.ID, Page: 1, PageSize: 10})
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

func TestFSVersionRepoDuplicateNumberConflict(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	fr := NewRepository(pool)
	vr := NewVersionRepository(pool)
	_, dvID := seedDatasetWithVersion(t, ctx, pool)
	fs, err := fr.Create(ctx, CreateInput{DatasetVersionID: dvID, Name: uniqueFSName("fvd")})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, "ALTER TABLE feature_set_versions DISABLE TRIGGER trg_feature_set_versions_no_delete")
		cleanupFeatureSet(ctx, pool, fs.ID)
		_, _ = pool.Exec(ctx, "ALTER TABLE feature_set_versions ENABLE TRIGGER trg_feature_set_versions_no_delete")
	})
	if _, err := vr.Create(ctx, fsVersionCreateInput{FeatureSetID: fs.ID, VersionNumber: 1, DatasetVersionID: dvID, StorageKey: "k1"}); err != nil {
		t.Fatalf("first: %v", err)
	}
	_, err = vr.Create(ctx, fsVersionCreateInput{FeatureSetID: fs.ID, VersionNumber: 1, DatasetVersionID: dvID, StorageKey: "k2"})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("expected conflict, got %v", err)
	}
}

func TestFSVersionRepoImmutability(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	fr := NewRepository(pool)
	vr := NewVersionRepository(pool)
	_, dvID := seedDatasetWithVersion(t, ctx, pool)
	fs, err := fr.Create(ctx, CreateInput{DatasetVersionID: dvID, Name: uniqueFSName("fvi")})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, "ALTER TABLE feature_set_versions DISABLE TRIGGER trg_feature_set_versions_no_delete")
		cleanupFeatureSet(ctx, pool, fs.ID)
		_, _ = pool.Exec(ctx, "ALTER TABLE feature_set_versions ENABLE TRIGGER trg_feature_set_versions_no_delete")
	})
	v, err := vr.Create(ctx, fsVersionCreateInput{FeatureSetID: fs.ID, VersionNumber: 1, DatasetVersionID: dvID, StorageKey: "k"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := pool.Exec(ctx, "UPDATE feature_set_versions SET row_count = 999 WHERE id = $1", v.ID); err == nil {
		t.Fatal("expected UPDATE to be blocked by immutability trigger")
	}
	if _, err := pool.Exec(ctx, "DELETE FROM feature_set_versions WHERE id = $1", v.ID); err == nil {
		t.Fatal("expected DELETE to be blocked by immutability trigger")
	}
	// version still present
	if got, err := vr.GetByID(ctx, v.ID); err != nil || got == nil {
		t.Fatalf("version should still exist: %v", err)
	}
}
