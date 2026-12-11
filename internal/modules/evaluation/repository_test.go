package evaluation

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
		t.Skip("AIFORGE_DB_DSN not set; skipping evaluation integration test")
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

// seedModel creates the FK chain (org → workspace → dataset → dataset version
// → feature set → feature set version → training job → experiment → model)
// and returns the workspace and model ids.
func seedModel(t *testing.T, ctx context.Context, pool *db.Pool) (wsID, modelID uuid.UUID) {
	t.Helper()
	orgID := uuid.New()
	if _, err := pool.Exec(ctx,
		`INSERT INTO organizations (id, name, slug, status) VALUES ($1, $2, $3, 'active')`,
		orgID, "EV IT Org "+orgID.String()[:8], "ev-it-org-"+orgID.String()[:8]); err != nil {
		t.Fatalf("seed org: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, "ALTER TABLE dataset_versions DISABLE TRIGGER trg_dataset_versions_no_delete")
		_, _ = pool.Exec(ctx, "ALTER TABLE feature_set_versions DISABLE TRIGGER trg_feature_set_versions_no_delete")
		_, _ = pool.Exec(ctx, "DELETE FROM organizations WHERE id = $1", orgID)
		_, _ = pool.Exec(ctx, "ALTER TABLE feature_set_versions ENABLE TRIGGER trg_feature_set_versions_no_delete")
		_, _ = pool.Exec(ctx, "ALTER TABLE dataset_versions ENABLE TRIGGER trg_dataset_versions_no_delete")
	})
	wsID = uuid.New()
	if _, err := pool.Exec(ctx,
		`INSERT INTO workspaces (id, organization_id, name, slug, status) VALUES ($1, $2, $3, $4, 'active')`,
		wsID, orgID, "EV IT WS "+wsID.String()[:8], "ev-it-ws-"+wsID.String()[:8]); err != nil {
		t.Fatalf("seed ws: %v", err)
	}
	dsID := uuid.New()
	if _, err := pool.Exec(ctx,
		`INSERT INTO datasets (id, workspace_id, name, source, status, storage_key) VALUES ($1, $2, $3, 'upload', 'validated', 'staging/x.csv')`,
		dsID, wsID, "ev-ds-"+dsID.String()[:8]); err != nil {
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
		fsID, dvID, "ev-fs-"+fsID.String()[:8]); err != nil {
		t.Fatalf("seed feature set: %v", err)
	}
	fsvID := uuid.New()
	if _, err := pool.Exec(ctx,
		`INSERT INTO feature_set_versions (id, feature_set_id, version_number, dataset_version_id, storage_key) VALUES ($1, $2, 1, $3, 'fs/v1/f.csv')`,
		fsvID, fsID, dvID); err != nil {
		t.Fatalf("seed feature set version: %v", err)
	}
	jobID := uuid.New()
	if _, err := pool.Exec(ctx,
		`INSERT INTO training_jobs (id, workspace_id, feature_set_version_id, algorithm) VALUES ($1, $2, $3, 'rf')`,
		jobID, wsID, fsvID); err != nil {
		t.Fatalf("seed training job: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM training_jobs WHERE id = $1", jobID) })
	expID := uuid.New()
	if _, err := pool.Exec(ctx,
		`INSERT INTO experiments (id, workspace_id, job_id, feature_set_version_id, algorithm, status, artifact_ref)
		 VALUES ($1, $2, $3, $4, 'rf', 'succeeded', 'models/x/y.bin')`,
		expID, wsID, jobID, fsvID); err != nil {
		t.Fatalf("seed experiment: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM experiments WHERE id = $1", expID) })
	modelID = uuid.New()
	if _, err := pool.Exec(ctx,
		`INSERT INTO models (id, workspace_id, name, version, stage, experiment_id, feature_set_version_id, algorithm, artifact_ref)
		 VALUES ($1, $2, $3, 1, 'candidate', $4, $5, 'rf', 'models/x/y.bin')`,
		modelID, wsID, "ev-model-"+modelID.String()[:8], expID, fsvID); err != nil {
		t.Fatalf("seed model: %v", err)
	}
	return wsID, modelID
}

func TestRepoCreateGetRoundTrip(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	wsID, modelID := seedModel(t, ctx, pool)
	r := NewRepository(pool)

	split := Split{TrainRatio: 0.6, ValidationRatio: 0.1, TestRatio: 0.3, Seed: 7}
	j, err := r.Create(ctx, SubmitInput{WorkspaceID: wsID, ModelID: modelID}, split)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if j.Status != StatusQueued {
		t.Fatalf("status = %s", j.Status)
	}
	got, err := r.GetByID(ctx, j.ID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if got.Split != split {
		t.Fatalf("split round-trip = %+v, want %+v", got.Split, split)
	}
}

func TestRepoCreateFKNotFound(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	wsID, _ := seedModel(t, ctx, pool)
	r := NewRepository(pool)

	_, err := r.Create(ctx, SubmitInput{WorkspaceID: wsID, ModelID: uuid.New()}, DefaultSplit())
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("err = %v, want not_found", err)
	}
}

func TestRepoStatusAndReportLifecycle(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	wsID, modelID := seedModel(t, ctx, pool)
	r := NewRepository(pool)

	j, err := r.Create(ctx, SubmitInput{WorkspaceID: wsID, ModelID: modelID}, DefaultSplit())
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	running, err := r.UpdateStatus(ctx, j.ID, StatusRunning, "")
	if err != nil {
		t.Fatalf("UpdateStatus running: %v", err)
	}
	if running.StartedAt == nil {
		t.Fatalf("started_at not set")
	}
	report := map[string]any{
		"problem_type": "classification",
		"metrics":      map[string]any{"accuracy": 0.91, "f1": 0.9},
		"confusion_matrix": []any{
			[]any{float64(40), float64(5)},
			[]any{float64(3), float64(52)},
		},
	}
	if _, err := r.UpdateReport(ctx, j.ID, report); err != nil {
		t.Fatalf("UpdateReport: %v", err)
	}
	done, err := r.UpdateStatus(ctx, j.ID, StatusSucceeded, "")
	if err != nil {
		t.Fatalf("UpdateStatus succeeded: %v", err)
	}
	if done.FinishedAt == nil {
		t.Fatalf("finished_at not set")
	}
	got, err := r.GetByID(ctx, j.ID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	metrics, ok := got.Report["metrics"].(map[string]any)
	if !ok || metrics["accuracy"] != 0.91 {
		t.Fatalf("report round-trip = %+v", got.Report)
	}

	latest, err := r.LatestSucceededByModel(ctx, modelID)
	if err != nil {
		t.Fatalf("LatestSucceededByModel: %v", err)
	}
	if latest.ID != j.ID {
		t.Fatalf("latest = %s, want %s", latest.ID, j.ID)
	}
}

func TestRepoListIsolationAndFilter(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	wsA, modelA := seedModel(t, ctx, pool)
	wsB, modelB := seedModel(t, ctx, pool)
	r := NewRepository(pool)

	for i := 0; i < 2; i++ {
		if _, err := r.Create(ctx, SubmitInput{WorkspaceID: wsA, ModelID: modelA}, DefaultSplit()); err != nil {
			t.Fatalf("Create A%d: %v", i, err)
		}
	}
	if _, err := r.Create(ctx, SubmitInput{WorkspaceID: wsB, ModelID: modelB}, DefaultSplit()); err != nil {
		t.Fatalf("Create B: %v", err)
	}

	jobs, total, err := r.List(ctx, ListParams{WorkspaceID: wsA})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(jobs) != 2 || total != 2 {
		t.Fatalf("ws A: got %d/%d, want 2/2", len(jobs), total)
	}
	jobs, total, err = r.List(ctx, ListParams{WorkspaceID: wsB, ModelID: modelB, Status: StatusQueued})
	if err != nil {
		t.Fatalf("List filtered: %v", err)
	}
	if len(jobs) != 1 || total != 1 {
		t.Fatalf("ws B filtered: got %d/%d, want 1/1", len(jobs), total)
	}
}

func TestRepoLatestSucceededNone(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	_, modelID := seedModel(t, ctx, pool)
	r := NewRepository(pool)

	_, err := r.LatestSucceededByModel(ctx, modelID)
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("err = %v, want not_found", err)
	}
}
