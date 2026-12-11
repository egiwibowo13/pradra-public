package prediction

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/db"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// seedBatchFixtures creates the org/workspace/solution/capability a batch job
// row must reference, and registers cleanup.
func seedBatchFixtures(t *testing.T, pool *db.Pool, ctx context.Context) (workspaceID, capabilityID uuid.UUID) {
	t.Helper()
	orgID, wsID, solID, capID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	suffix := wsID.String()[:8]

	if _, err := pool.Exec(ctx,
		`INSERT INTO organizations (id, name, slug) VALUES ($1, $2, $3)`,
		orgID, "batch-test-"+suffix, "batch-test-"+suffix); err != nil {
		t.Fatalf("seed organization: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO workspaces (id, organization_id, name, slug) VALUES ($1, $2, $3, $4)`,
		wsID, orgID, "ws-"+suffix, "ws-"+suffix); err != nil {
		t.Fatalf("seed workspace: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO ai_solutions (id, workspace_id, name) VALUES ($1, $2, $3)`,
		solID, wsID, "sol-"+suffix); err != nil {
		t.Fatalf("seed ai_solution: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO ai_capabilities (id, solution_id, name, type) VALUES ($1, $2, $3, 'classification')`,
		capID, solID, "cap-"+suffix); err != nil {
		t.Fatalf("seed ai_capability: %v", err)
	}

	t.Cleanup(func() {
		c := context.Background()
		_, _ = pool.Exec(c, `DELETE FROM batch_prediction_jobs WHERE workspace_id = $1`, wsID)
		_, _ = pool.Exec(c, `DELETE FROM ai_capabilities WHERE id = $1`, capID)
		_, _ = pool.Exec(c, `DELETE FROM ai_solutions WHERE id = $1`, solID)
		_, _ = pool.Exec(c, `DELETE FROM workspaces WHERE id = $1`, wsID)
		_, _ = pool.Exec(c, `DELETE FROM organizations WHERE id = $1`, orgID)
	})
	return wsID, capID
}

func newBatchJobFixture(wsID, capID uuid.UUID) createBatchJob {
	return createBatchJob{
		WorkspaceID:  wsID,
		CapabilityID: capID,
		DeploymentID: uuid.New(),
		ArtifactRef:  "models/x/y.bin",
		InputSchema: map[string]any{"inputs": []any{
			map[string]any{"name": "age", "type": "number", "required": true},
		}},
		OutputSchema:  map[string]any{"outputs": []any{map[string]any{"name": "score"}}},
		InputKey:      "batch-predictions/in.jsonl",
		InputFormat:   FormatJSONL,
		ReferenceTime: time.Now().UTC().Truncate(time.Millisecond),
		TotalRows:     3,
	}
}

func TestBatchRepo_CreateGetLifecycle(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	wsID, capID := seedBatchFixtures(t, pool, ctx)
	r := NewBatchRepository(pool)

	in := newBatchJobFixture(wsID, capID)
	job, err := r.Create(ctx, in)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if job.Status != BatchQueued {
		t.Fatalf("status = %q, want queued", job.Status)
	}
	if job.ReferenceTime.UTC() != in.ReferenceTime {
		t.Fatalf("reference_time = %s, want %s", job.ReferenceTime.UTC(), in.ReferenceTime)
	}
	// The snapshotted contract must survive the jsonb round trip: it is what
	// the worker validates rows against.
	if job.InputSchema["inputs"] == nil {
		t.Fatalf("input_schema did not round-trip: %+v", job.InputSchema)
	}

	running, err := r.UpdateStatus(ctx, job.ID, BatchRunning)
	if err != nil {
		t.Fatalf("UpdateStatus(running): %v", err)
	}
	if running.StartedAt == nil {
		t.Fatal("started_at was not stamped on the running transition")
	}
	if running.FinishedAt != nil {
		t.Fatal("finished_at was stamped before the job finished")
	}

	if err := r.UpdateProgress(ctx, job.ID, 2, 1); err != nil {
		t.Fatalf("UpdateProgress: %v", err)
	}
	mid, _ := r.GetByID(ctx, job.ID)
	if mid.ProcessedRows != 2 || mid.FailedRows != 1 {
		t.Fatalf("progress = %d/%d, want 2/1", mid.ProcessedRows, mid.FailedRows)
	}

	done, err := r.Finish(ctx, job.ID, BatchSucceeded, 3, 3, 1, "batch-predictions/out.csv", "")
	if err != nil {
		t.Fatalf("Finish: %v", err)
	}
	if done.Status != BatchSucceeded || done.OutputKey != "batch-predictions/out.csv" {
		t.Fatalf("finished job = %+v", done)
	}
	if done.FinishedAt == nil {
		t.Fatal("finished_at was not stamped")
	}
	if done.TotalRows != 3 || done.ProcessedRows != 3 {
		t.Fatalf("counters = %d/%d, want 3/3", done.TotalRows, done.ProcessedRows)
	}
}

func TestBatchRepo_GetMissingIsNotFound(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewBatchRepository(pool)

	_, err := r.GetByID(ctx, uuid.New())
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("err = %v, want not_found", err)
	}
}

func TestBatchRepo_ListFiltersByWorkspaceStatusCapability(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	wsID, capID := seedBatchFixtures(t, pool, ctx)
	r := NewBatchRepository(pool)

	queued, err := r.Create(ctx, newBatchJobFixture(wsID, capID))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	other, err := r.Create(ctx, newBatchJobFixture(wsID, capID))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if _, err := r.UpdateStatus(ctx, other.ID, BatchRunning); err != nil {
		t.Fatalf("UpdateStatus: %v", err)
	}

	all, total, err := r.List(ctx, BatchListParams{WorkspaceID: wsID})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if total != 2 || len(all) != 2 {
		t.Fatalf("list = %d items (total %d), want 2", len(all), total)
	}

	onlyQueued, total, err := r.List(ctx, BatchListParams{WorkspaceID: wsID, Status: BatchQueued})
	if err != nil {
		t.Fatalf("List(status): %v", err)
	}
	if total != 1 || len(onlyQueued) != 1 || onlyQueued[0].ID != queued.ID {
		t.Fatalf("status filter returned %d items", len(onlyQueued))
	}

	byCap, total, err := r.List(ctx, BatchListParams{WorkspaceID: wsID, CapabilityID: capID})
	if err != nil {
		t.Fatalf("List(capability): %v", err)
	}
	if total != 2 || len(byCap) != 2 {
		t.Fatalf("capability filter returned %d items", len(byCap))
	}

	none, total, err := r.List(ctx, BatchListParams{WorkspaceID: wsID, CapabilityID: uuid.New()})
	if err != nil {
		t.Fatalf("List(other capability): %v", err)
	}
	if total != 0 || len(none) != 0 {
		t.Fatalf("unknown capability returned %d items", len(none))
	}

	// A different workspace must not see this workspace's jobs.
	empty, total, err := r.List(ctx, BatchListParams{WorkspaceID: uuid.New()})
	if err != nil {
		t.Fatalf("List(other workspace): %v", err)
	}
	if total != 0 || len(empty) != 0 {
		t.Fatalf("workspace scoping leaked %d jobs", len(empty))
	}
}

func TestBatchRepo_StatusCheckRejectsUnknownValue(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	wsID, capID := seedBatchFixtures(t, pool, ctx)
	r := NewBatchRepository(pool)

	job, err := r.Create(ctx, newBatchJobFixture(wsID, capID))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	// The DB CHECK constraint is the last line of defence behind the service's
	// transition rules.
	if _, err := r.UpdateStatus(ctx, job.ID, BatchStatus("bogus")); err == nil {
		t.Fatal("UpdateStatus accepted a status the CHECK constraint forbids")
	}
}
