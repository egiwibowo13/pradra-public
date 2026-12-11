package agenttool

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
		t.Skip("AIFORGE_DB_DSN not set; skipping agenttool repository integration test")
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

// seedCapability creates org → workspace → solution → capability and returns
// (orgID, capabilityID).
func seedCapability(t *testing.T, pool *db.Pool, ctx context.Context) (uuid.UUID, uuid.UUID) {
	t.Helper()
	suffix := uuid.NewString()[:8]
	var orgID, wsID, solID, capID uuid.UUID
	if err := pool.QueryRow(ctx,
		`INSERT INTO organizations (name, slug) VALUES ($1, $2) RETURNING id`,
		"agt-"+suffix, "agt-"+suffix).Scan(&orgID); err != nil {
		t.Fatalf("insert organization: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`INSERT INTO workspaces (organization_id, name, slug) VALUES ($1, $2, $3) RETURNING id`,
		orgID, "agt-ws", "agt-ws-"+suffix).Scan(&wsID); err != nil {
		t.Fatalf("insert workspace: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`INSERT INTO ai_solutions (workspace_id, name) VALUES ($1, $2) RETURNING id`,
		wsID, "agt-sol-"+suffix).Scan(&solID); err != nil {
		t.Fatalf("insert solution: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`INSERT INTO ai_capabilities (solution_id, name, type) VALUES ($1, $2, 'agent') RETURNING id`,
		solID, "agt-cap-"+suffix).Scan(&capID); err != nil {
		t.Fatalf("insert capability (type agent — migration 0042 must admit it): %v", err)
	}
	return orgID, capID
}

// TestRepoToolsAndGrants exercises registry CRUD, the org-name uniqueness, the
// allowlist join, and the ungranted-not-resolvable rule on a real Postgres.
func TestRepoToolsAndGrants(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	repo := NewRepository(pool)
	orgID, capID := seedCapability(t, pool, ctx)

	tool, err := repo.Create(ctx, UpsertInput{
		OrgID: orgID, Name: "Dataset Stats", Description: "row counts",
		InputSchema:  map[string]any{"inputs": []any{map[string]any{"name": "dataset_id", "type": "string", "required": true}}},
		OutputSchema: map[string]any{},
		SideEffect:   ReadOnly, CostWeight: 1, Backing: BackingNative,
		BackingRef: map[string]any{"kind": NativeDatasetStats}, Status: StatusEnabled,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if tool.SideEffect != ReadOnly || tool.BackingRef["kind"] != NativeDatasetStats {
		t.Fatalf("round-trip mismatch: %+v", tool)
	}

	// Name uniqueness is case-insensitive within the org.
	if _, err := repo.Create(ctx, UpsertInput{
		OrgID: orgID, Name: "dataset stats", SideEffect: ReadOnly, Backing: BackingNative,
		InputSchema: map[string]any{}, OutputSchema: map[string]any{},
		BackingRef: map[string]any{"kind": NativeDatasetStats}, Status: StatusEnabled,
	}); err == nil {
		t.Fatal("duplicate name must conflict")
	} else if de := domerr.As(err); de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("want conflict, got %v", err)
	}

	// Ungranted → not resolvable.
	if _, err := repo.GetGranted(ctx, capID, "Dataset Stats"); err == nil {
		t.Fatal("ungranted tool must not resolve")
	}

	if _, err := repo.Grant(ctx, capID, tool.ID, nil); err != nil {
		t.Fatalf("Grant: %v", err)
	}
	got, err := repo.GetGranted(ctx, capID, "dataset STATS") // name lookup is case-insensitive
	if err != nil || got.ID != tool.ID {
		t.Fatalf("GetGranted: %v (%v)", got, err)
	}
	grants, err := repo.ListGrants(ctx, capID)
	if err != nil || len(grants) != 1 || grants[0].Tool == nil || grants[0].Tool.ID != tool.ID {
		t.Fatalf("ListGrants: %v (%v)", grants, err)
	}

	// A soft-deleted tool stops resolving even while the grant row exists.
	if err := repo.Delete(ctx, tool.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := repo.GetGranted(ctx, capID, "Dataset Stats"); err == nil {
		t.Fatal("deleted tool must not resolve through a grant")
	}
}
