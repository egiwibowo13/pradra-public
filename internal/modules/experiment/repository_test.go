package experiment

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
		t.Skip("AIFORGE_DB_DSN not set; skipping experiment integration test")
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

// seedJob creates an org, workspace, dataset, dataset version, feature set
// version, and a training job, returning the workspace, feature set version,
// and job ids (experiment FK inputs).
func seedJob(t *testing.T, ctx context.Context, pool *db.Pool) (wsID, fsvID, jobID uuid.UUID) {
	t.Helper()
	orgID := uuid.New()
	if _, err := pool.Exec(ctx,
		`INSERT INTO organizations (id, name, slug, status) VALUES ($1, $2, $3, 'active')`,
		orgID, "EXP IT Org "+orgID.String()[:8], "exp-it-org-"+orgID.String()[:8]); err != nil {
		t.Fatalf("seed org: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, "ALTER TABLE dataset_versions DISABLE TRIGGER trg_dataset_versions_no_delete")
		_, _ = pool.Exec(ctx, "DELETE FROM organizations WHERE id = $1", orgID)
		_, _ = pool.Exec(ctx, "ALTER TABLE dataset_versions ENABLE TRIGGER trg_dataset_versions_no_delete")
	})
	wsID = uuid.New()
	if _, err := pool.Exec(ctx,
		`INSERT INTO workspaces (id, organization_id, name, slug, status) VALUES ($1, $2, $3, $4, 'active')`,
		wsID, orgID, "EXP IT WS "+wsID.String()[:8], "exp-it-ws-"+wsID.String()[:8]); err != nil {
		t.Fatalf("seed ws: %v", err)
	}
	dsID := uuid.New()
	if _, err := pool.Exec(ctx,
		`INSERT INTO datasets (id, workspace_id, name, source, status, storage_key) VALUES ($1, $2, $3, 'upload', 'validated', 'staging/x.csv')`,
		dsID, wsID, "exp-ds-"+dsID.String()[:8]); err != nil {
		t.Fatalf("seed dataset: %v", err)
	}
	dvID := uuid.New()
	if _, err := pool.Exec(ctx,
		`INSERT INTO dataset_versions (id, dataset_id, version_number, storage_key) VALUES ($1, $2, 1, 'versions/x/v1/s.csv')`,
		dvID, dsID); err != nil {
		t.Fatalf("seed dataset version: %v", err)
	}
	fsID := uuid.New()
	if _, err := pool.Exec(ctx,
		`INSERT INTO feature_sets (id, dataset_version_id, name, status) VALUES ($1, $2, $3, 'draft')`,
		fsID, dvID, "exp-fs-"+fsID.String()[:8]); err != nil {
		t.Fatalf("seed feature set: %v", err)
	}
	fsvID = uuid.New()
	if _, err := pool.Exec(ctx,
		`INSERT INTO feature_set_versions (id, feature_set_id, version_number, dataset_version_id, storage_key) VALUES ($1, $2, 1, $3, 'fs/v1/f.csv')`,
		fsvID, fsID, dvID); err != nil {
		t.Fatalf("seed feature set version: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, "ALTER TABLE feature_set_versions DISABLE TRIGGER trg_feature_set_versions_no_delete")
		_, _ = pool.Exec(ctx, "DELETE FROM feature_sets WHERE id = $1", fsID)
		_, _ = pool.Exec(ctx, "ALTER TABLE feature_set_versions ENABLE TRIGGER trg_feature_set_versions_no_delete")
	})
	jobID = uuid.New()
	if _, err := pool.Exec(ctx,
		`INSERT INTO training_jobs (id, workspace_id, feature_set_version_id, algorithm) VALUES ($1, $2, $3, 'rf')`,
		jobID, wsID, fsvID); err != nil {
		t.Fatalf("seed training job: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM training_jobs WHERE id = $1", jobID) })
	return wsID, fsvID, jobID
}

func TestRepoCreateGetByID(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	wsID, fsvID, jobID := seedJob(t, ctx, pool)
	e, err := r.Create(ctx, CreateInput{
		WorkspaceID: wsID, JobID: jobID, FeatureSetVersionID: fsvID,
		Algorithm: "rf", Params: map[string]any{"n_estimators": 100},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if e.Status != StatusRunning {
		t.Errorf("status = %q, want running", e.Status)
	}
	if e.Params["n_estimators"] != float64(100) {
		t.Errorf("params not stored: %+v", e.Params)
	}
	got, err := r.GetByID(ctx, e.ID)
	if err != nil || got.JobID != jobID {
		t.Fatalf("GetByID: %v", err)
	}
	byJob, err := r.GetByJobID(ctx, jobID)
	if err != nil || byJob.ID != e.ID {
		t.Fatalf("GetByJobID: %v", err)
	}
}

func TestRepoCreateDuplicateJob(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	wsID, fsvID, jobID := seedJob(t, ctx, pool)
	if _, err := r.Create(ctx, CreateInput{WorkspaceID: wsID, JobID: jobID, FeatureSetVersionID: fsvID, Algorithm: "rf"}); err != nil {
		t.Fatalf("first create: %v", err)
	}
	_, err := r.Create(ctx, CreateInput{WorkspaceID: wsID, JobID: jobID, FeatureSetVersionID: fsvID, Algorithm: "rf"})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("expected conflict for duplicate job, got %v", err)
	}
}

func TestRepoCreateFKNotFound(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	_, err := r.Create(ctx, CreateInput{WorkspaceID: uuid.New(), JobID: uuid.New(), FeatureSetVersionID: uuid.New(), Algorithm: "rf"})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("expected not-found for missing refs, got %v", err)
	}
}

func TestRepoListFilters(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	wsID, fsvID, jobID := seedJob(t, ctx, pool)
	if _, err := r.Create(ctx, CreateInput{WorkspaceID: wsID, JobID: jobID, FeatureSetVersionID: fsvID, Algorithm: "rf"}); err != nil {
		t.Fatalf("create: %v", err)
	}
	exps, total, err := r.List(ctx, ListParams{WorkspaceID: wsID, Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if total != 1 || len(exps) != 1 {
		t.Fatalf("total=%d len=%d, want 1/1", total, len(exps))
	}
	exps, total, err = r.List(ctx, ListParams{WorkspaceID: wsID, Algorithm: "gbm", Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("List algorithm filter: %v", err)
	}
	if total != 0 || len(exps) != 0 {
		t.Fatalf("algorithm filter: total=%d len=%d, want 0/0", total, len(exps))
	}
}

func TestRepoFinalize(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	wsID, fsvID, jobID := seedJob(t, ctx, pool)
	e, err := r.Create(ctx, CreateInput{WorkspaceID: wsID, JobID: jobID, FeatureSetVersionID: fsvID, Algorithm: "rf"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	fin, err := r.Finalize(ctx, e.ID, FinalizeInput{
		Status: StatusSucceeded, Metrics: map[string]any{"accuracy": 0.9},
		ArtifactRef: "models/x/y.bin", LogsRef: "logs/x/y.log",
	})
	if err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	if fin.Status != StatusSucceeded || fin.ArtifactRef != "models/x/y.bin" || fin.EndedAt == nil {
		t.Fatalf("finalize = %+v", fin)
	}
	if fin.Metrics["accuracy"] != 0.9 {
		t.Errorf("metrics not stored: %+v", fin.Metrics)
	}
}

func TestRepoGetByIDNotFound(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	_, err := r.GetByID(ctx, uuid.New())
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("expected not-found, got %v", err)
	}
}
