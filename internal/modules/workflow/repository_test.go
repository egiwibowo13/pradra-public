package workflow

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/db"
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
		t.Skip("AIFORGE_DB_DSN not set; skipping workflow repository integration test")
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

func seedWorkspace(t *testing.T, pool *db.Pool, ctx context.Context) uuid.UUID {
	t.Helper()
	suffix := uuid.NewString()[:8]
	var orgID, wsID uuid.UUID
	if err := pool.QueryRow(ctx,
		`INSERT INTO organizations (name, slug) VALUES ($1, $2) RETURNING id`,
		"wf-"+suffix, "wf-"+suffix).Scan(&orgID); err != nil {
		t.Fatalf("insert organization: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`INSERT INTO workspaces (organization_id, name, slug) VALUES ($1, $2, $3) RETURNING id`,
		orgID, "ws-"+suffix, "ws-"+suffix).Scan(&wsID); err != nil {
		t.Fatalf("insert workspace: %v", err)
	}
	return wsID
}

func TestRepositoryRoundTrip(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	wsID := seedWorkspace(t, pool, ctx)
	r := NewRepository(pool)

	capID := uuid.New()
	def := Definition{
		Start: "predict",
		Steps: []Step{
			{Key: "predict", Type: StepCapability, CapabilityID: &capID,
				Inputs: map[string]string{"x": "$trigger.x"}, Next: "approve"},
			{Key: "approve", Type: StepApproval, TTLSeconds: 60},
		},
	}
	wf, err := r.CreateWithVersion(ctx,
		&Workflow{WorkspaceID: wsID, Name: "roundtrip", Status: WorkflowActive},
		&Version{Definition: def, ValidationStatus: Valid})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if wf.CurrentVersionID == nil {
		t.Fatal("valid version should become current")
	}

	got, err := r.GetWorkflow(ctx, wf.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.CurrentVersion == nil || len(got.CurrentVersion.Definition.Steps) != 2 {
		t.Fatalf("definition did not round-trip: %+v", got.CurrentVersion)
	}

	// A second workflow with the same name in the workspace conflicts.
	if _, err := r.CreateWithVersion(ctx,
		&Workflow{WorkspaceID: wsID, Name: "roundtrip", Status: WorkflowActive},
		&Version{Definition: def, ValidationStatus: Valid}); err == nil {
		t.Fatal("duplicate name in workspace should conflict")
	}

	run, err := r.CreateRun(ctx, &Run{
		WorkflowID: wf.ID, WorkflowVersionID: *wf.CurrentVersionID, WorkspaceID: wsID,
		Trigger: RunTriggerAPI, Status: RunQueued,
		Input:    map[string]any{"x": 1.0},
		Snapshot: Snapshot{Definition: def, Deployments: map[string]DeploymentRef{}},
	})
	if err != nil {
		t.Fatalf("create run: %v", err)
	}

	// Insert a step run, then update it in place (a retry) — attempt bumps, id
	// stays, one row per (run, step).
	expires := time.Now().Add(time.Minute).UTC()
	sr, err := r.UpsertStepRun(ctx, &StepRun{
		RunID: run.ID, StepKey: "approve", StepType: StepApproval,
		Status: StepAwaitingApproval, Attempt: 1, IdempotencyKey: run.ID.String() + ":approve",
		ExpiresAt: &expires,
	})
	if err != nil {
		t.Fatalf("upsert step: %v", err)
	}
	sr.Attempt = 2
	sr2, err := r.UpsertStepRun(ctx, sr)
	if err != nil {
		t.Fatalf("upsert step (update): %v", err)
	}
	if sr2.ID != sr.ID || sr2.Attempt != 2 {
		t.Fatalf("retry should update the same row: id %v->%v attempt %d", sr.ID, sr2.ID, sr2.Attempt)
	}

	got2, err := r.GetRun(ctx, run.ID)
	if err != nil {
		t.Fatalf("get run: %v", err)
	}
	if len(got2.Steps) != 1 {
		t.Fatalf("want 1 step run, got %d", len(got2.Steps))
	}

	// The parked approval is due for expiry.
	due, err := r.ListExpiredApprovals(ctx, time.Now().Add(2*time.Minute))
	if err != nil {
		t.Fatalf("list expired: %v", err)
	}
	found := false
	for _, e := range due {
		if e.ID == sr.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("parked approval past TTL should be listed as expired")
	}
}
