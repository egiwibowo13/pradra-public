package ai_capability

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_solution"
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
		t.Skip("AIFORGE_DB_DSN not set; skipping ai_capability integration test")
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

// seedSolution creates an org + workspace + solution and returns the solution id.
func seedSolution(t *testing.T, ctx context.Context, pool *db.Pool) uuid.UUID {
	t.Helper()
	orgID := uuid.New()
	if _, err := pool.Exec(ctx,
		`INSERT INTO organizations (id, name, slug, status) VALUES ($1, $2, $3, 'active')`,
		orgID, "Cap IT Org "+orgID.String()[:8], "cap-it-org-"+orgID.String()[:8]); err != nil {
		t.Fatalf("seed org: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM organizations WHERE id = $1", orgID) })
	wsID := uuid.New()
	if _, err := pool.Exec(ctx,
		`INSERT INTO workspaces (id, organization_id, name, slug, status) VALUES ($1, $2, $3, $4, 'active')`,
		wsID, orgID, "Cap IT WS", "cap-it-ws-"+wsID.String()[:8]); err != nil {
		t.Fatalf("seed ws: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM workspaces WHERE id = $1", wsID) })
	solRepo := ai_solution.NewRepository(pool)
	sol, err := solRepo.Create(ctx, ai_solution.CreateInput{WorkspaceID: wsID, Name: "cap-it-sol-" + uuid.NewString()[:8]})
	if err != nil {
		t.Fatalf("seed solution: %v", err)
	}
	return sol.ID
}

func cleanupCapability(ctx context.Context, pool *db.Pool, id uuid.UUID) {
	if id == (uuid.UUID{}) {
		return
	}
	_, _ = pool.Exec(ctx, "DELETE FROM ai_capabilities WHERE id = $1", id)
}

func TestRepoCreateGet(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	solID := seedSolution(t, ctx, pool)

	c, err := r.Create(ctx, CreateInput{
		SolutionID: solID, Name: "Predictive Maintenance", Type: TypeClassification,
		InputSchema: map[string]any{"inputs": []any{map[string]any{"name": "age", "type": "number"}}},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { cleanupCapability(ctx, pool, c.ID) })
	if c.Status != StatusDraft {
		t.Errorf("status = %q, want draft", c.Status)
	}
	if c.InputSchema["inputs"] == nil {
		t.Error("input schema not persisted")
	}

	got, err := r.GetByID(ctx, c.ID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if got.Name != "Predictive Maintenance" {
		t.Errorf("name = %q", got.Name)
	}
}

func TestRepoCreateSolutionNotFound(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	_, err := r.Create(ctx, CreateInput{SolutionID: uuid.New(), Name: "X", Type: TypeClassification})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("expected not-found for missing solution, got %v", err)
	}
}

func TestRepoCreateNameConflict(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	solID := seedSolution(t, ctx, pool)
	name := "dup-cap-" + uuid.NewString()[:8]
	c, err := r.Create(ctx, CreateInput{SolutionID: solID, Name: name, Type: TypeRegression})
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	t.Cleanup(func() { cleanupCapability(ctx, pool, c.ID) })
	_, err = r.Create(ctx, CreateInput{SolutionID: solID, Name: name, Type: TypeRegression})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("expected conflict, got %v", err)
	}
}

func TestRepoListBySolution(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	solA := seedSolution(t, ctx, pool)
	solB := seedSolution(t, ctx, pool)
	var ids []uuid.UUID
	for i := 0; i < 2; i++ {
		c, err := r.Create(ctx, CreateInput{SolutionID: solA, Name: "cap-a-" + uuid.NewString()[:8], Type: TypeClassification})
		if err != nil {
			t.Fatalf("create A: %v", err)
		}
		ids = append(ids, c.ID)
	}
	cB, err := r.Create(ctx, CreateInput{SolutionID: solB, Name: "cap-b-" + uuid.NewString()[:8], Type: TypeClassification})
	if err != nil {
		t.Fatalf("create B: %v", err)
	}
	ids = append(ids, cB.ID)
	t.Cleanup(func() {
		for _, id := range ids {
			cleanupCapability(ctx, pool, id)
		}
	})
	caps, total, err := r.ListBySolution(ctx, ListParams{SolutionID: solA, Page: 1, PageSize: 100})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if total != 2 || len(caps) != 2 {
		t.Errorf("solA: total=%d len=%d, want 2/2", total, len(caps))
	}
	for _, c := range caps {
		if c.SolutionID != solA {
			t.Errorf("isolation leak: capability belongs to %v", c.SolutionID)
		}
	}
}

func TestRepoDelete(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	solID := seedSolution(t, ctx, pool)
	c, err := r.Create(ctx, CreateInput{SolutionID: solID, Name: "del-" + uuid.NewString()[:8], Type: TypeClassification})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(func() { cleanupCapability(ctx, pool, c.ID) })
	if err := r.Delete(ctx, c.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	_, err = r.GetByID(ctx, c.ID)
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("expected not-found after delete, got %v", err)
	}
}

func TestRepoUpdateAcceptanceCriteria(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	solID := seedSolution(t, ctx, pool)

	c, err := r.Create(ctx, CreateInput{SolutionID: solID, Name: "Gate Cap", Type: TypeClassification})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { cleanupCapability(ctx, pool, c.ID) })
	if !c.AcceptanceCriteria.IsEmpty() {
		t.Fatalf("new capability should have empty criteria, got %+v", c.AcceptanceCriteria)
	}

	crit := AcceptanceCriteria{Rules: []AcceptanceRule{
		{Metric: "accuracy", Operator: OpGTE, Threshold: 0.85},
		{Metric: "f1", Operator: OpGT, Threshold: 0.7},
	}}
	updated, err := r.Update(ctx, c.ID, UpdateInput{AcceptanceCriteria: &crit})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if len(updated.AcceptanceCriteria.Rules) != 2 {
		t.Fatalf("criteria not persisted: %+v", updated.AcceptanceCriteria)
	}

	got, err := r.GetByID(ctx, c.ID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if got.AcceptanceCriteria.Rules[0].Metric != "accuracy" ||
		got.AcceptanceCriteria.Rules[0].Operator != OpGTE ||
		got.AcceptanceCriteria.Rules[0].Threshold != 0.85 {
		t.Fatalf("criteria round-trip = %+v", got.AcceptanceCriteria.Rules)
	}
}
