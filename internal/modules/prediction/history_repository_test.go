package prediction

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
		t.Skip("AIFORGE_DB_DSN not set; skipping prediction history integration test")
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

func TestHistoryRepo_InsertListDelete(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewHistoryRepository(pool)
	depID := uuid.New()
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM prediction_history WHERE deployment_id = $1", depID) })

	uid := uuid.New()
	if err := r.Insert(ctx, &HistoryEvent{
		DeploymentID: depID, CapabilityID: uuid.New(), UserID: &uid,
		Inputs: map[string]any{"age": 33.0}, Outputs: map[string]any{"score": 0.9},
		Status: HistorySucceeded, LatencyMs: 12,
	}); err != nil {
		t.Fatalf("Insert: %v", err)
	}

	items, total, err := r.ListByDeployment(ctx, HistoryQuery{DeploymentID: depID})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if total != 1 || len(items) != 1 {
		t.Fatalf("got %d (total %d), want 1", len(items), total)
	}
	got := items[0]
	if got.Inputs["age"] != 33.0 || got.Outputs["score"] != 0.9 || got.LatencyMs != 12 {
		t.Fatalf("round-trip mismatch: %+v", got)
	}
	if got.UserID == nil || *got.UserID != uid {
		t.Fatalf("user id mismatch: %+v", got.UserID)
	}
}

func TestHistoryRepo_TimeRangeAndRetention(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewHistoryRepository(pool)
	depID := uuid.New()
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM prediction_history WHERE deployment_id = $1", depID) })

	// Seed an old row and a fresh row with explicit timestamps.
	old := time.Now().Add(-48 * time.Hour)
	fresh := time.Now()
	for _, ts := range []time.Time{old, fresh} {
		if _, err := pool.Exec(ctx,
			`INSERT INTO prediction_history (deployment_id, capability_id, status, created_at) VALUES ($1, $2, 'succeeded', $3)`,
			depID, uuid.New(), ts); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}

	// Time range: only the fresh row falls in the last 24h.
	from := time.Now().Add(-24 * time.Hour)
	items, total, err := r.ListByDeployment(ctx, HistoryQuery{DeploymentID: depID, From: &from})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if total != 1 || len(items) != 1 {
		t.Fatalf("time-range got %d (total %d), want 1", len(items), total)
	}

	// Retention: delete rows older than 24h → removes the old row only.
	deleted, err := r.DeleteOlderThan(ctx, time.Now().Add(-24*time.Hour))
	if err != nil {
		t.Fatalf("DeleteOlderThan: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("deleted = %d, want 1", deleted)
	}
	_, total, _ = r.ListByDeployment(ctx, HistoryQuery{DeploymentID: depID})
	if total != 1 {
		t.Fatalf("after retention total = %d, want 1", total)
	}
}
