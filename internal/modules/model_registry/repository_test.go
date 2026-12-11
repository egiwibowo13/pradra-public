package model_registry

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
		t.Skip("AIFORGE_DB_DSN not set; skipping model_registry integration test")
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

// seedExperiment creates an org, workspace, dataset, dataset version, feature
// set version, training job, and a succeeded experiment, returning the
// workspace, feature set version, and experiment ids (model FK inputs).
func seedExperiment(t *testing.T, ctx context.Context, pool *db.Pool) (wsID, fsvID, expID uuid.UUID) {
	t.Helper()
	orgID := uuid.New()
	if _, err := pool.Exec(ctx,
		`INSERT INTO organizations (id, name, slug, status) VALUES ($1, $2, $3, 'active')`,
		orgID, "MR IT Org "+orgID.String()[:8], "mr-it-org-"+orgID.String()[:8]); err != nil {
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
		wsID, orgID, "MR IT WS "+wsID.String()[:8], "mr-it-ws-"+wsID.String()[:8]); err != nil {
		t.Fatalf("seed ws: %v", err)
	}
	dsID := uuid.New()
	if _, err := pool.Exec(ctx,
		`INSERT INTO datasets (id, workspace_id, name, source, status, storage_key) VALUES ($1, $2, $3, 'upload', 'validated', 'staging/x.csv')`,
		dsID, wsID, "mr-ds-"+dsID.String()[:8]); err != nil {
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
		fsID, dvID, "mr-fs-"+fsID.String()[:8]); err != nil {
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
	jobID := uuid.New()
	if _, err := pool.Exec(ctx,
		`INSERT INTO training_jobs (id, workspace_id, feature_set_version_id, algorithm) VALUES ($1, $2, $3, 'rf')`,
		jobID, wsID, fsvID); err != nil {
		t.Fatalf("seed training job: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM training_jobs WHERE id = $1", jobID) })
	expID = uuid.New()
	if _, err := pool.Exec(ctx,
		`INSERT INTO experiments (id, workspace_id, job_id, feature_set_version_id, algorithm, status, artifact_ref)
		 VALUES ($1, $2, $3, $4, 'rf', 'succeeded', 'models/x/y.bin')`,
		expID, wsID, jobID, fsvID); err != nil {
		t.Fatalf("seed experiment: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM experiments WHERE id = $1", expID) })
	return wsID, fsvID, expID
}

func TestRepoCreateAutoIncrementsVersion(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	wsID, fsvID, expID := seedExperiment(t, ctx, pool)

	m1, err := r.Create(ctx, RegisterCandidateInput{
		WorkspaceID: wsID, Name: "churn-model", ExperimentID: expID,
		FeatureSetVersionID: fsvID, Algorithm: "rf", ArtifactRef: "models/x/y.bin",
	})
	if err != nil {
		t.Fatalf("first Create: %v", err)
	}
	if m1.Version != 1 || m1.Stage != StageCandidate {
		t.Fatalf("first model = %+v, want version 1 candidate", m1)
	}

	// second experiment for a second registration under the same name
	_, _, expID2 := seedExperiment(t, ctx, pool)
	m2, err := r.Create(ctx, RegisterCandidateInput{
		WorkspaceID: wsID, Name: "churn-model", ExperimentID: expID2,
		FeatureSetVersionID: fsvID, Algorithm: "rf", ArtifactRef: "models/x/y2.bin",
	})
	if err != nil {
		t.Fatalf("second Create: %v", err)
	}
	if m2.Version != 2 {
		t.Fatalf("second model version = %d, want 2", m2.Version)
	}

	// a different name in the same workspace starts back at 1
	m3, err := r.Create(ctx, RegisterCandidateInput{
		WorkspaceID: wsID, Name: "other-model", ExperimentID: expID,
		FeatureSetVersionID: fsvID, Algorithm: "rf", ArtifactRef: "models/x/y.bin",
	})
	if err != nil {
		t.Fatalf("third Create: %v", err)
	}
	if m3.Version != 1 {
		t.Fatalf("different name version = %d, want 1", m3.Version)
	}
}

func TestRepoCreateFKNotFound(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	_, err := r.Create(ctx, RegisterCandidateInput{
		WorkspaceID: uuid.New(), Name: "m", ExperimentID: uuid.New(),
		FeatureSetVersionID: uuid.New(), Algorithm: "rf", ArtifactRef: "x",
	})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("expected not-found for missing refs, got %v", err)
	}
}

func TestRepoGetByID(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	wsID, fsvID, expID := seedExperiment(t, ctx, pool)
	m, err := r.Create(ctx, RegisterCandidateInput{
		WorkspaceID: wsID, Name: "m", ExperimentID: expID,
		FeatureSetVersionID: fsvID, Algorithm: "rf", ArtifactRef: "x",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := r.GetByID(ctx, m.ID)
	if err != nil || got.Name != "m" {
		t.Fatalf("GetByID: %v got=%+v", err, got)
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

func TestRepoListFilters(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	wsID, fsvID, expID := seedExperiment(t, ctx, pool)
	if _, err := r.Create(ctx, RegisterCandidateInput{
		WorkspaceID: wsID, Name: "m", ExperimentID: expID,
		FeatureSetVersionID: fsvID, Algorithm: "rf", ArtifactRef: "x",
	}); err != nil {
		t.Fatalf("create: %v", err)
	}
	models, total, err := r.List(ctx, ListParams{WorkspaceID: wsID, Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if total != 1 || len(models) != 1 {
		t.Fatalf("total=%d len=%d, want 1/1", total, len(models))
	}
	_, total, err = r.List(ctx, ListParams{WorkspaceID: wsID, Algorithm: "gbm", Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("List algorithm filter: %v", err)
	}
	if total != 0 {
		t.Fatalf("algorithm filter total=%d, want 0", total)
	}
}

func TestRepoUpdateStageAndPromotions(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	wsID, fsvID, expID := seedExperiment(t, ctx, pool)
	r := NewRepository(pool)

	m, err := r.Create(ctx, RegisterCandidateInput{
		WorkspaceID: wsID, Name: "stage-model", ExperimentID: expID,
		FeatureSetVersionID: fsvID, Algorithm: "rf", ArtifactRef: "models/s.bin",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	up, err := r.UpdateStage(ctx, m.ID, StageCandidate, StageStaging)
	if err != nil {
		t.Fatalf("UpdateStage: %v", err)
	}
	if up.Stage != StageStaging {
		t.Fatalf("stage = %s", up.Stage)
	}

	// Wrong from-stage → conflict.
	_, err = r.UpdateStage(ctx, m.ID, StageCandidate, StageProduction)
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("err = %v, want conflict", err)
	}
	// Unknown id → not found.
	_, err = r.UpdateStage(ctx, uuid.New(), StageCandidate, StageStaging)
	de = domerr.As(err)
	if de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("err = %v, want not_found", err)
	}

	p, err := r.CreatePromotion(ctx, PromotionInput{
		ModelID: m.ID, WorkspaceID: wsID, Action: ActionPublish,
		FromStage: StageCandidate, ToStage: StageStaging,
		Detail: map[string]any{"note": "it"},
	})
	if err != nil {
		t.Fatalf("CreatePromotion: %v", err)
	}
	if p.Detail["note"] != "it" {
		t.Fatalf("detail round-trip: %+v", p.Detail)
	}
	promos, err := r.ListPromotionsByModel(ctx, m.ID)
	if err != nil {
		t.Fatalf("ListPromotionsByModel: %v", err)
	}
	if len(promos) != 1 || promos[0].Action != ActionPublish {
		t.Fatalf("promotions = %+v", promos)
	}
}

func TestRepoListActivationsByCapability(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	wsID, fsvID, expID := seedExperiment(t, ctx, pool)
	r := NewRepository(pool)

	m, err := r.Create(ctx, RegisterCandidateInput{
		WorkspaceID: wsID, Name: "act-model", ExperimentID: expID,
		FeatureSetVersionID: fsvID, Algorithm: "rf", ArtifactRef: "models/a.bin",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	capID := uuid.New()
	if _, err := pool.Exec(ctx,
		`INSERT INTO ai_solutions (id, workspace_id, name) VALUES ($1, $2, $3)`,
		capID, wsID, "act-sol-"+capID.String()[:8]); err != nil {
		t.Fatalf("seed solution: %v", err)
	}
	solID := capID
	capID = uuid.New()
	if _, err := pool.Exec(ctx,
		`INSERT INTO ai_capabilities (id, solution_id, name, type) VALUES ($1, $2, $3, 'classification')`,
		capID, solID, "act-cap-"+capID.String()[:8]); err != nil {
		t.Fatalf("seed capability: %v", err)
	}

	for _, action := range []PromotionAction{ActionActivate, ActionArchive, ActionRollback} {
		if _, err := r.CreatePromotion(ctx, PromotionInput{
			ModelID: m.ID, WorkspaceID: wsID, Action: action,
			CapabilityID: &capID,
		}); err != nil {
			t.Fatalf("CreatePromotion %s: %v", action, err)
		}
	}
	acts, err := r.ListActivationsByCapability(ctx, capID)
	if err != nil {
		t.Fatalf("ListActivationsByCapability: %v", err)
	}
	if len(acts) != 2 {
		t.Fatalf("got %d activations, want 2 (archive excluded)", len(acts))
	}
	if acts[0].Action != ActionRollback {
		t.Fatalf("newest first expected, got %+v", acts[0])
	}
}
