package training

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
		t.Skip("AIFORGE_DB_DSN not set; skipping training integration test")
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

// seedFeatureSetVersion creates an org, workspace, dataset, dataset version, and
// feature set with a materialized version, returning the workspace id and the
// feature set version id (a training job input).
func seedFeatureSetVersion(t *testing.T, ctx context.Context, pool *db.Pool) (uuid.UUID, uuid.UUID) {
	t.Helper()
	orgID := uuid.New()
	if _, err := pool.Exec(ctx,
		`INSERT INTO organizations (id, name, slug, status) VALUES ($1, $2, $3, 'active')`,
		orgID, "TR IT Org "+orgID.String()[:8], "tr-it-org-"+orgID.String()[:8]); err != nil {
		t.Fatalf("seed org: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, "ALTER TABLE dataset_versions DISABLE TRIGGER trg_dataset_versions_no_delete")
		_, _ = pool.Exec(ctx, "DELETE FROM organizations WHERE id = $1", orgID)
		_, _ = pool.Exec(ctx, "ALTER TABLE dataset_versions ENABLE TRIGGER trg_dataset_versions_no_delete")
	})
	wsID := uuid.New()
	if _, err := pool.Exec(ctx,
		`INSERT INTO workspaces (id, organization_id, name, slug, status) VALUES ($1, $2, $3, $4, 'active')`,
		wsID, orgID, "TR IT WS "+wsID.String()[:8], "tr-it-ws-"+wsID.String()[:8]); err != nil {
		t.Fatalf("seed ws: %v", err)
	}
	dsID := uuid.New()
	if _, err := pool.Exec(ctx,
		`INSERT INTO datasets (id, workspace_id, name, source, status, storage_key) VALUES ($1, $2, $3, 'upload', 'validated', 'staging/x.csv')`,
		dsID, wsID, "tr-ds-"+dsID.String()[:8]); err != nil {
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
		fsID, dvID, "tr-fs-"+fsID.String()[:8]); err != nil {
		t.Fatalf("seed feature set: %v", err)
	}
	fsvID := uuid.New()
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
	return wsID, fsvID
}

func uniqueAlgo() string { return "rf-" + uuid.NewString()[:8] }

func cleanupJob(ctx context.Context, pool *db.Pool, id uuid.UUID) {
	if id == (uuid.UUID{}) {
		return
	}
	_, _ = pool.Exec(ctx, "DELETE FROM training_jobs WHERE id = $1", id)
}

func TestRepoCreateGet(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	wsID, fsvID := seedFeatureSetVersion(t, ctx, pool)
	j, err := r.Create(ctx, SubmitInput{
		WorkspaceID: wsID, FeatureSetVersionID: fsvID, Algorithm: uniqueAlgo(),
		Hyperparams: map[string]any{"n_estimators": 100}, MaxAttempts: 3,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { cleanupJob(ctx, pool, j.ID) })
	if j.Status != StatusQueued {
		t.Errorf("status = %q, want queued", j.Status)
	}
	if j.MaxAttempts != 3 {
		t.Errorf("max_attempts = %d, want 3", j.MaxAttempts)
	}
	got, err := r.GetByID(ctx, j.ID)
	if err != nil || got.Algorithm != j.Algorithm {
		t.Fatalf("GetByID: %v", err)
	}
}

func TestRepoCreateFKNotFound(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	_, err := r.Create(ctx, SubmitInput{WorkspaceID: uuid.New(), FeatureSetVersionID: uuid.New(), Algorithm: "x"})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("expected not-found for missing workspace, got %v", err)
	}
}

func TestRepoListByWorkspace(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	wsID, fsvID := seedFeatureSetVersion(t, ctx, pool)
	var ids []uuid.UUID
	for i := 0; i < 2; i++ {
		j, err := r.Create(ctx, SubmitInput{WorkspaceID: wsID, FeatureSetVersionID: fsvID, Algorithm: uniqueAlgo()})
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		ids = append(ids, j.ID)
	}
	t.Cleanup(func() {
		for _, id := range ids {
			cleanupJob(ctx, pool, id)
		}
	})
	jobs, total, err := r.List(ctx, ListParams{WorkspaceID: wsID, Page: 1, PageSize: 100})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if total != 2 || len(jobs) != 2 {
		t.Fatalf("total=%d len=%d, want 2/2", total, len(jobs))
	}
	for _, j := range jobs {
		if j.WorkspaceID != wsID {
			t.Errorf("isolation leak: job belongs to %v", j.WorkspaceID)
		}
	}
}

func TestRepoStatusTransitionsAndResult(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	wsID, fsvID := seedFeatureSetVersion(t, ctx, pool)
	j, err := r.Create(ctx, SubmitInput{WorkspaceID: wsID, FeatureSetVersionID: fsvID, Algorithm: uniqueAlgo()})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(func() { cleanupJob(ctx, pool, j.ID) })

	run, err := r.UpdateStatus(ctx, j.ID, StatusRunning)
	if err != nil || run.Status != StatusRunning || run.Attempt != 1 {
		t.Fatalf("running: %v attempt=%d", err, run.Attempt)
	}
	if run.StartedAt == nil {
		t.Error("started_at not set on running")
	}
	res, err := r.UpdateResult(ctx, j.ID, map[string]any{"metrics": map[string]any{"acc": 0.9}}, "")
	if err != nil || res.Result["metrics"] == nil {
		t.Fatalf("UpdateResult: %v res=%+v", err, res)
	}
	done, err := r.UpdateStatus(ctx, j.ID, StatusSucceeded)
	if err != nil || done.Status != StatusSucceeded || done.FinishedAt == nil {
		t.Fatalf("succeeded: %v", err)
	}
}
