package deployment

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
		t.Skip("AIFORGE_DB_DSN not set; skipping deployment integration test")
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

// seedTarget creates the full chain a deployment references — org, workspace,
// dataset, feature set, experiment, a production model, solution, and
// capability — returning the workspace, capability, and model version ids.
func seedTarget(t *testing.T, ctx context.Context, pool *db.Pool) (wsID, capID, modelID uuid.UUID) {
	t.Helper()
	sfx := uuid.New().String()[:8]
	orgID := uuid.New()
	if _, err := pool.Exec(ctx,
		`INSERT INTO organizations (id, name, slug, status) VALUES ($1, $2, $3, 'active')`,
		orgID, "DEP Org "+sfx, "dep-org-"+sfx); err != nil {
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
		wsID, orgID, "DEP WS "+sfx, "dep-ws-"+sfx); err != nil {
		t.Fatalf("seed ws: %v", err)
	}
	dsID := uuid.New()
	if _, err := pool.Exec(ctx,
		`INSERT INTO datasets (id, workspace_id, name, source, status, storage_key) VALUES ($1, $2, $3, 'upload', 'validated', 'staging/x.csv')`,
		dsID, wsID, "dep-ds-"+sfx); err != nil {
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
		fsID, dvID, "dep-fs-"+sfx); err != nil {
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
	expID := uuid.New()
	if _, err := pool.Exec(ctx,
		`INSERT INTO experiments (id, workspace_id, job_id, feature_set_version_id, algorithm, status, artifact_ref)
		 VALUES ($1, $2, $3, $4, 'rf', 'succeeded', 'models/x/y.bin')`,
		expID, wsID, jobID, fsvID); err != nil {
		t.Fatalf("seed experiment: %v", err)
	}
	modelID = uuid.New()
	if _, err := pool.Exec(ctx,
		`INSERT INTO models (id, workspace_id, name, version, stage, experiment_id, feature_set_version_id, algorithm, artifact_ref)
		 VALUES ($1, $2, $3, 1, 'production', $4, $5, 'rf', 'models/x/y.bin')`,
		modelID, wsID, "dep-model-"+sfx, expID, fsvID); err != nil {
		t.Fatalf("seed model: %v", err)
	}
	solID := uuid.New()
	if _, err := pool.Exec(ctx,
		`INSERT INTO ai_solutions (id, workspace_id, name) VALUES ($1, $2, $3)`,
		solID, wsID, "dep-sol-"+sfx); err != nil {
		t.Fatalf("seed solution: %v", err)
	}
	capID = uuid.New()
	if _, err := pool.Exec(ctx,
		`INSERT INTO ai_capabilities (id, solution_id, name, type) VALUES ($1, $2, $3, 'classification')`,
		capID, solID, "dep-cap-"+sfx); err != nil {
		t.Fatalf("seed capability: %v", err)
	}
	return wsID, capID, modelID
}

func newRecord(wsID, capID, modelID uuid.UUID) createRecord {
	return createRecord{
		WorkspaceID:    wsID,
		CapabilityID:   capID,
		ModelVersionID: modelID,
		Environment:    EnvProduction,
		Status:         StatusRunning,
		Endpoint:       endpointFor(capID),
		RuntimeConfig:  map[string]any{"replicas": 1},
	}
}

func TestRepoCreateGetDelete(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	wsID, capID, modelID := seedTarget(t, ctx, pool)

	d, err := r.Create(ctx, newRecord(wsID, capID, modelID))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if d.Status != StatusRunning || d.Endpoint == "" {
		t.Fatalf("unexpected deployment %+v", d)
	}
	if rc, ok := d.RuntimeConfig["replicas"]; !ok || rc == nil {
		t.Fatalf("runtime_config round-trip failed: %+v", d.RuntimeConfig)
	}

	got, err := r.GetByID(ctx, d.ID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if got.ID != d.ID {
		t.Fatalf("GetByID mismatch")
	}

	if err := r.Delete(ctx, d.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := r.GetByID(ctx, d.ID); err == nil {
		t.Fatal("expected not found after delete")
	}
}

func TestRepoUniquePerCapabilityEnv(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	wsID, capID, modelID := seedTarget(t, ctx, pool)

	d, err := r.Create(ctx, newRecord(wsID, capID, modelID))
	if err != nil {
		t.Fatalf("first Create: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM deployments WHERE id = $1", d.ID) })

	_, err = r.Create(ctx, newRecord(wsID, capID, modelID))
	if err == nil {
		t.Fatal("expected conflict on duplicate capability+environment")
	}
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("err = %v, want conflict", err)
	}
}

func TestRepoUpdateStatus(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	wsID, capID, modelID := seedTarget(t, ctx, pool)

	d, err := r.Create(ctx, newRecord(wsID, capID, modelID))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM deployments WHERE id = $1", d.ID) })

	upd, err := r.UpdateStatus(ctx, d.ID, StatusStopped)
	if err != nil {
		t.Fatalf("UpdateStatus: %v", err)
	}
	if upd.Status != StatusStopped {
		t.Fatalf("status = %s, want stopped", upd.Status)
	}
}

func TestRepoListFilters(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	wsID, capID, modelID := seedTarget(t, ctx, pool)

	d, err := r.Create(ctx, newRecord(wsID, capID, modelID))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM deployments WHERE id = $1", d.ID) })

	items, total, err := r.List(ctx, ListParams{CapabilityID: capID})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if total != 1 || len(items) != 1 {
		t.Fatalf("List returned %d items (total %d), want 1", len(items), total)
	}
}
