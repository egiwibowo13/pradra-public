package monitoring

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
		t.Skip("AIFORGE_DB_DSN not set; skipping drift repository integration test")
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

// seedModel inserts the org → workspace → dataset → dataset_version →
// feature_set → feature_set_version → experiment → model chain a baseline's
// foreign keys require, and returns the workspace, model, and dataset version.
func seedModel(t *testing.T, pool *db.Pool, ctx context.Context) (workspaceID, modelID, datasetVersionID uuid.UUID) {
	t.Helper()
	suffix := uuid.NewString()[:8]

	var orgID uuid.UUID
	if err := pool.QueryRow(ctx, `
INSERT INTO organizations (name, slug) VALUES ($1, $2) RETURNING id`,
		"drift-test-"+suffix, "drift-test-"+suffix).Scan(&orgID); err != nil {
		t.Fatalf("insert organization: %v", err)
	}
	if err := pool.QueryRow(ctx, `
INSERT INTO workspaces (organization_id, name, slug) VALUES ($1, $2, $3) RETURNING id`,
		orgID, "ws-"+suffix, "ws-"+suffix).Scan(&workspaceID); err != nil {
		t.Fatalf("insert workspace: %v", err)
	}

	var datasetID uuid.UUID
	if err := pool.QueryRow(ctx, `
INSERT INTO datasets (workspace_id, name, storage_key, status)
VALUES ($1, $2, $3, 'validated') RETURNING id`,
		workspaceID, "ds-"+suffix, "datasets/"+suffix+".csv").Scan(&datasetID); err != nil {
		t.Fatalf("insert dataset: %v", err)
	}
	if err := pool.QueryRow(ctx, `
INSERT INTO dataset_versions (dataset_id, version_number, storage_key)
VALUES ($1, 1, $2) RETURNING id`,
		datasetID, "datasets/"+suffix+"/v1.csv").Scan(&datasetVersionID); err != nil {
		t.Fatalf("insert dataset_version: %v", err)
	}

	var featureSetID uuid.UUID
	if err := pool.QueryRow(ctx, `
INSERT INTO feature_sets (dataset_version_id, name, features, target_column, problem_type, status)
VALUES ($1, $2, '[]'::jsonb, 'churned', 'classification', 'active') RETURNING id`,
		datasetVersionID, "fs-"+suffix).Scan(&featureSetID); err != nil {
		t.Fatalf("insert feature_set: %v", err)
	}
	var fsvID uuid.UUID
	if err := pool.QueryRow(ctx, `
INSERT INTO feature_set_versions (feature_set_id, version_number, dataset_version_id, storage_key)
VALUES ($1, 1, $2, $3) RETURNING id`,
		featureSetID, datasetVersionID, "features/"+suffix+"/v1.csv").Scan(&fsvID); err != nil {
		t.Fatalf("insert feature_set_version: %v", err)
	}

	var jobID uuid.UUID
	if err := pool.QueryRow(ctx, `
INSERT INTO training_jobs (workspace_id, feature_set_version_id, algorithm, status)
VALUES ($1, $2, 'lightgbm', 'succeeded') RETURNING id`,
		workspaceID, fsvID).Scan(&jobID); err != nil {
		t.Fatalf("insert training_job: %v", err)
	}
	var experimentID uuid.UUID
	if err := pool.QueryRow(ctx, `
INSERT INTO experiments (workspace_id, job_id, feature_set_version_id, algorithm, status)
VALUES ($1, $2, $3, 'lightgbm', 'succeeded') RETURNING id`,
		workspaceID, jobID, fsvID).Scan(&experimentID); err != nil {
		t.Fatalf("insert experiment: %v", err)
	}
	if err := pool.QueryRow(ctx, `
INSERT INTO models (workspace_id, name, version, stage, experiment_id, feature_set_version_id, algorithm, artifact_ref)
VALUES ($1, $2, 1, 'production', $3, $4, 'lightgbm', $5) RETURNING id`,
		workspaceID, "model-"+suffix, experimentID, fsvID, "models/"+suffix+"/artifact.bin").Scan(&modelID); err != nil {
		t.Fatalf("insert model: %v", err)
	}

	// Tear down in FK order: drift rows first, then the workspace (which
	// cascades datasets/models/experiments), then the organization — the
	// workspace → organization FK is ON DELETE RESTRICT, so the org cannot go
	// first (§6.1).
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = pool.Exec(cleanupCtx, `DELETE FROM drift_runs WHERE workspace_id = $1`, workspaceID)
		_, _ = pool.Exec(cleanupCtx, `DELETE FROM drift_baselines WHERE workspace_id = $1`, workspaceID)
		_, _ = pool.Exec(cleanupCtx, `DELETE FROM workspaces WHERE id = $1`, workspaceID)
		_, _ = pool.Exec(cleanupCtx, `DELETE FROM organizations WHERE id = $1`, orgID)
	})
	return workspaceID, modelID, datasetVersionID
}

func TestDriftRepo_BaselineRoundTrip(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewDriftRepository(pool)
	wsID, modelID, dvID := seedModel(t, pool, ctx)

	if _, err := r.GetBaseline(ctx, modelID); err == nil {
		t.Fatal("expected NOT_FOUND before the baseline is created")
	} else if de := domerr.As(err); de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("err = %v, want a not_found domain error", err)
	}

	target := buildCategoricalBaseline("churned", map[string]int64{"yes": 25, "no": 75}, 0)
	in := &Baseline{
		WorkspaceID:      wsID,
		ModelID:          modelID,
		DatasetVersionID: dvID,
		RowCount:         100,
		Features: []ColumnBaseline{
			buildNumericBaseline("age", numericValues(100), 3),
			buildCategoricalBaseline("city", map[string]int64{"jakarta": 60, "bandung": 40}, 0),
		},
		Target: &target,
	}
	created, err := r.CreateBaseline(ctx, in)
	if err != nil {
		t.Fatalf("CreateBaseline: %v", err)
	}

	got, err := r.GetBaseline(ctx, modelID)
	if err != nil {
		t.Fatalf("GetBaseline: %v", err)
	}
	if got.ID != created.ID || got.RowCount != 100 {
		t.Errorf("baseline = %+v, want id %s row_count 100", got, created.ID)
	}
	if len(got.Features) != 2 {
		t.Fatalf("features = %d, want 2", len(got.Features))
	}
	// The unbounded numeric edges must survive the jsonb round trip as nulls.
	age := got.Features[0]
	if age.Name != "age" || age.Kind != KindNumeric {
		t.Fatalf("first feature = %s/%s, want age/numeric", age.Name, age.Kind)
	}
	if age.Bins[0].Lower != nil {
		t.Error("unbounded lower edge did not survive the jsonb round trip")
	}
	if got.Target == nil || got.Target.Name != "churned" {
		t.Errorf("target = %+v, want the churned baseline", got.Target)
	}
}

// Two drift runs can race to build the same baseline. The loser must read back
// the winner's row, not fail on the unique constraint.
func TestDriftRepo_CreateBaselineIsIdempotent(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewDriftRepository(pool)
	wsID, modelID, dvID := seedModel(t, pool, ctx)

	in := &Baseline{
		WorkspaceID: wsID, ModelID: modelID, DatasetVersionID: dvID, RowCount: 10,
		Features: []ColumnBaseline{buildNumericBaseline("age", numericValues(10), 0)},
	}
	first, err := r.CreateBaseline(ctx, in)
	if err != nil {
		t.Fatalf("first CreateBaseline: %v", err)
	}
	second, err := r.CreateBaseline(ctx, in)
	if err != nil {
		t.Fatalf("second CreateBaseline: %v", err)
	}
	if first.ID != second.ID {
		t.Errorf("second create returned id %s, want the existing %s", second.ID, first.ID)
	}
}

func TestDriftRepo_RunsListAndLatest(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewDriftRepository(pool)
	wsID, modelID, _ := seedModel(t, pool, ctx)
	depID := uuid.New()

	if _, err := r.LatestRun(ctx, depID); err == nil {
		t.Fatal("expected NOT_FOUND with no runs recorded")
	}

	now := time.Now().UTC()
	score := 0.42
	for i := 0; i < 3; i++ {
		run := &DriftRun{
			WorkspaceID: wsID, DeploymentID: depID, ModelID: modelID,
			Status:      RunSucceeded,
			WindowStart: now.Add(-time.Hour), WindowEnd: now,
			SampleCount: 100 + i, DatasetDriftScore: float64(i) / 10,
			Severity: SeverityLow,
			Features: []FeatureDrift{{Name: "age", Kind: KindNumeric, PSI: 0.01, KL: 0.005, Severity: SeverityLow}},
		}
		if i == 2 {
			run.PredictionDriftScore = &score
			run.Severity = SeverityHigh
		}
		if _, err := r.CreateRun(ctx, run); err != nil {
			t.Fatalf("CreateRun: %v", err)
		}
		time.Sleep(2 * time.Millisecond) // distinct created_at for ordering
	}

	runs, total, err := r.ListRuns(ctx, DriftRunListParams{DeploymentID: depID})
	if err != nil {
		t.Fatalf("ListRuns: %v", err)
	}
	if total != 3 || len(runs) != 3 {
		t.Fatalf("runs = %d, total = %d, want 3/3", len(runs), total)
	}
	if len(runs[0].Features) != 1 || runs[0].Features[0].Name != "age" {
		t.Errorf("features did not round trip: %+v", runs[0].Features)
	}

	latest, err := r.LatestRun(ctx, depID)
	if err != nil {
		t.Fatalf("LatestRun: %v", err)
	}
	if latest.PredictionDriftScore == nil || *latest.PredictionDriftScore != score {
		t.Errorf("latest prediction_drift_score = %v, want %v", latest.PredictionDriftScore, score)
	}
	if latest.Severity != SeverityHigh {
		t.Errorf("latest severity = %q, want high", latest.Severity)
	}

	// A run with no prediction drift stores NULL, not 0 — "not measured" and
	// "measured as zero" are different facts.
	byID, err := r.GetRun(ctx, runs[len(runs)-1].ID)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	if byID.PredictionDriftScore != nil {
		t.Errorf("prediction_drift_score = %v, want nil", *byID.PredictionDriftScore)
	}
}

func TestDriftRepo_SkippedRunPersists(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewDriftRepository(pool)
	wsID, modelID, _ := seedModel(t, pool, ctx)
	depID := uuid.New()

	now := time.Now().UTC()
	run, err := r.CreateRun(ctx, &DriftRun{
		WorkspaceID: wsID, DeploymentID: depID, ModelID: modelID,
		Status: RunSkipped, WindowStart: now.Add(-time.Hour), WindowEnd: now,
		SampleCount: 4, Severity: SeverityLow,
	})
	if err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	if run.Status != RunSkipped || run.SampleCount != 4 {
		t.Errorf("run = %+v, want a skipped run with 4 samples", run)
	}
	if run.Features == nil {
		t.Error("features should decode to an empty slice, not nil")
	}
}
