package toolworker

import (
	"context"
	"os"
	"sync"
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
		t.Skip("AIFORGE_DB_DSN not set; skipping toolworker repository integration test")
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

// seedOrgAndTool creates an org plus one external agent tool bound to a fresh
// pool, and returns everything the queue tests need.
func seedOrgAndTool(t *testing.T, pool *db.Pool, ctx context.Context, repo Repository) (uuid.UUID, *Pool, uuid.UUID) {
	t.Helper()
	suffix := uuid.NewString()[:8]
	var orgID uuid.UUID
	if err := pool.QueryRow(ctx,
		`INSERT INTO organizations (name, slug) VALUES ($1, $2) RETURNING id`,
		"tw-"+suffix, "tw-"+suffix).Scan(&orgID); err != nil {
		t.Fatalf("insert organization: %v", err)
	}
	p, err := repo.CreatePool(ctx, PoolUpsertInput{OrgID: orgID, Name: "acme-" + suffix, Status: PoolActive})
	if err != nil {
		t.Fatalf("CreatePool: %v", err)
	}
	var toolID uuid.UUID
	if err := pool.QueryRow(ctx, `
INSERT INTO agent_tools (org_id, name, side_effect_class, backing, backing_ref, managed_by, worker_pool_id)
VALUES ($1, $2, 'read_only', 'external', $3::jsonb, 'sdk', $4)
RETURNING id`, orgID, "get_order_status-"+suffix,
		`{"transport":"worker","pool":"acme"}`, p.ID).Scan(&toolID); err != nil {
		// This also proves migration 0051 widened the backing CHECK: an
		// 'external' row is rejected outright without it.
		t.Fatalf("insert external agent tool: %v", err)
	}
	return orgID, p, toolID
}

// TestRepoPoolAndJobRoundTrip covers pool uniqueness, worker upsert, and a full
// enqueue → claim → complete cycle on a real Postgres.
func TestRepoPoolAndJobRoundTrip(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	repo := NewRepository(pool)
	orgID, p, toolID := seedOrgAndTool(t, pool, ctx, repo)

	// Pool names are unique per org, case-insensitively.
	if _, err := repo.CreatePool(ctx, PoolUpsertInput{OrgID: orgID, Name: p.Name, Status: PoolActive}); err == nil {
		t.Fatal("duplicate pool name was accepted")
	} else if de := domerr.As(err); de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("want CONFLICT, got %v", err)
	}

	// A reconnecting worker updates its row rather than leaking a new one.
	if _, err := repo.UpsertWorker(ctx, p.ID, "w1", "0.1.0", []string{"a"}); err != nil {
		t.Fatalf("UpsertWorker: %v", err)
	}
	if _, err := repo.UpsertWorker(ctx, p.ID, "w1", "0.2.0", []string{"a", "b"}); err != nil {
		t.Fatalf("UpsertWorker (reconnect): %v", err)
	}
	workers, err := repo.ListWorkers(ctx, p.ID)
	if err != nil {
		t.Fatalf("ListWorkers: %v", err)
	}
	if len(workers) != 1 || workers[0].SDKVersion != "0.2.0" || len(workers[0].ToolNames) != 2 {
		t.Fatalf("reconnect should update in place, got %+v", workers)
	}

	principal := map[string]any{"tenant_id": "store-a"}
	job, err := repo.Enqueue(ctx, &Job{
		PoolID: p.ID, ToolID: toolID, ToolName: "get_order_status",
		Args: map[string]any{"order_id": float64(12345)}, Principal: principal, MaxAttempts: 2,
	})
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	if job.Status != JobPending {
		t.Fatalf("want pending, got %s", job.Status)
	}

	claimed, err := repo.Claim(ctx, p.ID, "w1", time.Minute)
	if err != nil || claimed == nil {
		t.Fatalf("Claim: %v (job=%v)", err, claimed)
	}
	// The principal must survive the jsonb round trip — this is what the
	// developer's handler scopes with.
	if claimed.Principal["tenant_id"] != "store-a" {
		t.Fatalf("principal did not round-trip: %+v", claimed.Principal)
	}
	if claimed.Attempt != 1 || claimed.LeaseExpiresAt == nil {
		t.Fatalf("claim should stamp attempt and lease, got %+v", claimed)
	}

	// A second claim finds nothing: the only job is taken.
	if again, err := repo.Claim(ctx, p.ID, "w2", time.Minute); err != nil || again != nil {
		t.Fatalf("a claimed job was handed out twice: %v %+v", err, again)
	}

	// Another worker cannot complete someone else's job.
	if _, err := repo.Complete(ctx, job.ID, "w2", map[string]any{"x": 1}, ""); err == nil {
		t.Fatal("a worker completed a job it does not hold the lease on")
	}

	done, err := repo.Complete(ctx, job.ID, "w1", map[string]any{"status": "in_transit"}, "")
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if done.Status != JobSucceeded || done.Result["status"] != "in_transit" || done.FinishedAt == nil {
		t.Fatalf("unexpected terminal job: %+v", done)
	}
}

// TestRepoClaimIsExclusive is the reason Claim uses FOR UPDATE SKIP LOCKED:
// N replicas polling the same pool must each get a DIFFERENT job, and one job
// must never be handed to two workers.
func TestRepoClaimIsExclusive(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	repo := NewRepository(pool)
	_, p, toolID := seedOrgAndTool(t, pool, ctx, repo)

	const jobs = 5
	for i := 0; i < jobs; i++ {
		if _, err := repo.Enqueue(ctx, &Job{
			PoolID: p.ID, ToolID: toolID, ToolName: "get_order_status", MaxAttempts: 1,
		}); err != nil {
			t.Fatalf("Enqueue: %v", err)
		}
	}

	const workers = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	seen := map[uuid.UUID]int{}
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			j, err := repo.Claim(ctx, p.ID, "w"+uuid.NewString()[:4], time.Minute)
			if err != nil || j == nil {
				return
			}
			mu.Lock()
			seen[j.ID]++
			mu.Unlock()
		}(i)
	}
	wg.Wait()

	if len(seen) != jobs {
		t.Fatalf("want all %d jobs claimed exactly once, got %d distinct", jobs, len(seen))
	}
	for id, n := range seen {
		if n != 1 {
			t.Fatalf("job %s was claimed %d times", id, n)
		}
	}
}

// TestRepoReapExpired proves the retry asymmetry on real SQL: a job with
// attempts left returns to the queue, one without is failed. max_attempts is 1
// for every write tool, which is what stops a refund from being re-sent.
func TestRepoReapExpired(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	repo := NewRepository(pool)
	_, p, toolID := seedOrgAndTool(t, pool, ctx, repo)

	retryable, err := repo.Enqueue(ctx, &Job{
		PoolID: p.ID, ToolID: toolID, ToolName: "read_tool", MaxAttempts: 2,
	})
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	writeOnce, err := repo.Enqueue(ctx, &Job{
		PoolID: p.ID, ToolID: toolID, ToolName: "issue_refund", MaxAttempts: 1,
	})
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}

	// Claim both with an already-expired lease (negative duration), simulating
	// two workers that died holding their jobs.
	for i := 0; i < 2; i++ {
		if _, err := repo.Claim(ctx, p.ID, "dead-worker", -time.Second); err != nil {
			t.Fatalf("Claim: %v", err)
		}
	}

	requeued, failed, err := repo.ReapExpired(ctx)
	if err != nil {
		t.Fatalf("ReapExpired: %v", err)
	}
	if requeued != 1 || failed != 1 {
		t.Fatalf("want 1 requeued + 1 failed, got %d/%d", requeued, failed)
	}

	r, err := repo.GetJob(ctx, retryable.ID)
	if err != nil {
		t.Fatalf("GetJob: %v", err)
	}
	if r.Status != JobPending {
		t.Fatalf("a retryable job should return to the queue, got %s", r.Status)
	}
	w, err := repo.GetJob(ctx, writeOnce.ID)
	if err != nil {
		t.Fatalf("GetJob: %v", err)
	}
	if w.Status != JobFailed {
		t.Fatalf("a single-attempt job must fail rather than be re-sent, got %s", w.Status)
	}
}

// A tool still pointing at a pool blocks the hard delete at the FK level. The
// service's soft delete has its own guard; this proves the database backs it up.
func TestRepoPoolDeleteRestrictedByTool(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	repo := NewRepository(pool)
	_, p, _ := seedOrgAndTool(t, pool, ctx, repo)

	_, err := pool.Exec(ctx, `DELETE FROM tool_worker_pools WHERE id = $1`, p.ID)
	if err == nil {
		t.Fatal("a pool with a bound tool was hard-deleted")
	}
}
