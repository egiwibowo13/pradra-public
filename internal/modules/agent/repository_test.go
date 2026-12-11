package agent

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
		t.Skip("AIFORGE_DB_DSN not set; skipping agent repository integration test")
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

func seedAgentCapability(t *testing.T, pool *db.Pool, ctx context.Context) (uuid.UUID, uuid.UUID, uuid.UUID) {
	t.Helper()
	suffix := uuid.NewString()[:8]
	var orgID, wsID, solID, capID uuid.UUID
	if err := pool.QueryRow(ctx,
		`INSERT INTO organizations (name, slug) VALUES ($1, $2) RETURNING id`,
		"agr-"+suffix, "agr-"+suffix).Scan(&orgID); err != nil {
		t.Fatalf("insert organization: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`INSERT INTO workspaces (organization_id, name, slug) VALUES ($1, $2, $3) RETURNING id`,
		orgID, "agr-ws", "agr-ws-"+suffix).Scan(&wsID); err != nil {
		t.Fatalf("insert workspace: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`INSERT INTO ai_solutions (workspace_id, name) VALUES ($1, $2) RETURNING id`,
		wsID, "agr-sol-"+suffix).Scan(&solID); err != nil {
		t.Fatalf("insert solution: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`INSERT INTO ai_capabilities (solution_id, name, type) VALUES ($1, $2, 'agent') RETURNING id`,
		solID, "agr-cap-"+suffix).Scan(&capID); err != nil {
		t.Fatalf("insert capability: %v", err)
	}
	return orgID, wsID, capID
}

// TestRepoRunTraceRoundTrip exercises config upsert, run + step persistence,
// the approval-expiry predicate, and the golden set / eval run tables against
// a real Postgres (migrations 0042 + 0043).
func TestRepoRunTraceRoundTrip(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	repo := NewRepository(pool)
	orgID, wsID, capID := seedAgentCapability(t, pool, ctx)

	// Config upsert + activate.
	capRun := 1.5
	cfg, err := repo.UpsertConfig(ctx, UpsertConfigInput{
		CapabilityID: capID, SystemPrompt: "be careful",
		MaxSteps: 5, MaxWallTimeSeconds: 60, MaxCostUSDPerRun: &capRun,
		ApprovalTTLSeconds: 60,
	})
	if err != nil {
		t.Fatalf("UpsertConfig: %v", err)
	}
	if cfg.Active || cfg.MaxSteps != 5 || *cfg.MaxCostUSDPerRun != 1.5 {
		t.Fatalf("config round-trip: %+v", cfg)
	}
	if _, err := repo.SetActive(ctx, capID, true); err != nil {
		t.Fatalf("SetActive: %v", err)
	}

	// Run + steps.
	run, err := repo.CreateRun(ctx, &Run{
		OrgID: orgID, WorkspaceID: wsID, CapabilityID: capID,
		Status: RunQueued, Goal: map[string]any{"objective": "x"}, ModelIdentifier: "m-1",
	})
	if err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	expires := time.Now().UTC().Add(-time.Minute) // already expired
	if _, err := repo.AppendStep(ctx, &Step{
		RunID: run.ID, Seq: 1, Kind: StepToolCall, Status: StepAwaitingApproval,
		ToolName: "create_order", Input: map[string]any{"sku": "X"}, ExpiresAt: &expires,
	}); err != nil {
		t.Fatalf("AppendStep: %v", err)
	}
	got, err := repo.GetRun(ctx, run.ID)
	if err != nil || len(got.Steps) != 1 || got.Steps[0].ToolName != "create_order" {
		t.Fatalf("GetRun with trace: %+v (%v)", got, err)
	}

	// Approval queue + expiry predicate.
	pend, err := repo.ListPendingApprovals(ctx, wsID)
	if err != nil || len(pend) != 1 {
		t.Fatalf("ListPendingApprovals: %v (%v)", pend, err)
	}
	expired, err := repo.ListExpiredApprovals(ctx, time.Now().UTC())
	if err != nil {
		t.Fatalf("ListExpiredApprovals: %v", err)
	}
	found := false
	for _, s := range expired {
		if s.RunID == run.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("expired approval not returned by the sweep predicate")
	}

	// Terminal update + day-cost sum.
	run = got
	run.Status = RunSucceeded
	run.CostUSD = 0.25
	run.Turns = 3
	now := time.Now().UTC()
	run.FinishedAt = &now
	if _, err := repo.UpdateRun(ctx, run); err != nil {
		t.Fatalf("UpdateRun: %v", err)
	}
	spent, err := repo.CostSince(ctx, capID, now.Add(-time.Hour))
	if err != nil || spent != 0.25 {
		t.Fatalf("CostSince = %v (%v), want 0.25", spent, err)
	}
	st, err := repo.HealthStats(ctx, capID, now.Add(-time.Hour))
	if err != nil || st.Runs != 1 || st.Succeeded != 1 {
		t.Fatalf("HealthStats = %+v (%v)", st, err)
	}

	// Golden sets + eval runs.
	evalRepo := NewEvalRepository(pool)
	set, err := evalRepo.CreateGoldenSet(ctx, CreateGoldenSetInput{
		CapabilityID: capID,
		Goals:        []GoldenGoal{{Goal: map[string]any{"objective": "x"}, Expected: map[string]any{"amount": 1.0}}},
		Activate:     true,
	})
	if err != nil || set.Version != 1 || !set.Active {
		t.Fatalf("CreateGoldenSet: %+v (%v)", set, err)
	}
	set2, err := evalRepo.CreateGoldenSet(ctx, CreateGoldenSetInput{
		CapabilityID: capID,
		Goals:        []GoldenGoal{{Goal: map[string]any{"objective": "y"}, Expected: map[string]any{"amount": 2.0}}},
		Activate:     true,
	})
	if err != nil || set2.Version != 2 {
		t.Fatalf("second set: %+v (%v)", set2, err)
	}
	active, err := evalRepo.GetActiveGoldenSet(ctx, capID)
	if err != nil || active.ID != set2.ID {
		t.Fatalf("single-active invariant broken: %+v (%v)", active, err)
	}

	er, err := evalRepo.CreateEvalRun(ctx, capID, set2.ID, set2.Version)
	if err != nil {
		t.Fatalf("CreateEvalRun: %v", err)
	}
	report := map[string]any{"metrics": map[string]any{MetricTaskSuccessRate: 1.0}}
	if _, err := evalRepo.FinishEvalRun(ctx, er.ID, EvalSucceeded, report, 1, ""); err != nil {
		t.Fatalf("FinishEvalRun: %v", err)
	}
	latest, err := evalRepo.LatestSucceededEvalRun(ctx, capID)
	if err != nil || latest.ID != er.ID {
		t.Fatalf("LatestSucceededEvalRun: %+v (%v)", latest, err)
	}
	if m, ok := latest.Report["metrics"].(map[string]any); !ok || m[MetricTaskSuccessRate] != 1.0 {
		t.Fatalf("report round-trip: %v", latest.Report)
	}
}
