package audit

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
		t.Skip("AIFORGE_DB_DSN not set; skipping audit integration test")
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

func cleanupAudit(ctx context.Context, pool *db.Pool) {
	_, _ = pool.Exec(ctx, "DELETE FROM audit_logs WHERE action LIKE 'itest.%' OR action = 'itest_login'")
}

func seedAuditUser(t *testing.T, ctx context.Context, pool *db.Pool) uuid.UUID {
	t.Helper()
	id := uuid.New()
	email := "audit-it-" + id.String()[:8] + "@example.com"
	if _, err := pool.Exec(ctx,
		`INSERT INTO users (id, email, display_name, type) VALUES ($1, $2, 'A', 'standard')`,
		id, email); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM users WHERE id = $1", id) })
	return id
}

func TestRepoInsertAndList(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	runID := uuid.NewString()[:8]
	createAction := "itest.create." + runID
	loginAction := "itest.login." + runID

	actor := seedAuditUser(t, ctx, pool)
	err := r.Insert(ctx, Event{
		ActorID:      &actor,
		ActorType:    ActorUser,
		Action:       createAction,
		ResourceType: "organization",
		Details:      map[string]any{"name": "Acme"},
		IP:           "10.0.0.1",
		RequestID:    "req_abc",
	})
	if err != nil {
		t.Fatalf("Insert: %v", err)
	}

	// Async service round-trip.
	svc := NewService(r, 4)
	defer svc.Close()
	svc.Record(ctx, Event{Action: loginAction, ResourceType: "auth", ActorType: ActorAnonymous})
	// Wait for drain.
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		_, total, _ := r.List(ctx, ListParams{Action: loginAction, Page: 1, PageSize: 10})
		if total == 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	logs, total, err := r.List(ctx, ListParams{Action: createAction, Page: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if total != 1 || len(logs) != 1 {
		t.Fatalf("expected 1 log, got total=%d len=%d", total, len(logs))
	}
	if logs[0].Details["name"] != "Acme" {
		t.Errorf("details.name = %v", logs[0].Details["name"])
	}
	if logs[0].IP == nil || *logs[0].IP != "10.0.0.1" {
		t.Errorf("ip not persisted: %v", logs[0].IP)
	}
	if logs[0].ActorID == nil || *logs[0].ActorID != actor {
		t.Errorf("actor not persisted: %v", logs[0].ActorID)
	}

	// Filter by resource_type returns at least our row.
	logs, total, err = r.List(ctx, ListParams{ResourceType: "organization", Page: 1, PageSize: 100})
	if err != nil {
		t.Fatalf("List by resource: %v", err)
	}
	found := false
	for _, l := range logs {
		if l.Action == createAction {
			found = true
		}
	}
	if !found {
		t.Errorf("expected to find our row in resource=organization list (total=%d)", total)
	}
}

func TestRepoImmutability(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	action := "itest.immutability." + uuid.NewString()[:8]

	if err := r.Insert(ctx, Event{Action: action, ResourceType: "organization", ActorType: ActorSystem}); err != nil {
		t.Fatalf("Insert: %v", err)
	}
	logs, _, err := r.List(ctx, ListParams{Action: action, Page: 1, PageSize: 10})
	if err != nil || len(logs) != 1 {
		t.Fatalf("List: err=%v len=%d", err, len(logs))
	}
	id := logs[0].ID

	// UPDATE must be rejected by the immutability trigger.
	_, err = pool.Exec(ctx, `UPDATE audit_logs SET action = 'tampered' WHERE id = $1`, id)
	if err == nil {
		t.Fatal("expected UPDATE on audit_logs to be rejected by immutability trigger")
	}
	// DELETE must be rejected too.
	_, err = pool.Exec(ctx, `DELETE FROM audit_logs WHERE id = $1`, id)
	if err == nil {
		t.Fatal("expected DELETE on audit_logs to be rejected by immutability trigger")
	}
}
