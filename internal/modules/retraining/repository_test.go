package retraining

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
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
		t.Skip("AIFORGE_DB_DSN not set; skipping retraining repository integration test")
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

// seedCapability inserts the org → workspace → solution → capability chain the
// policy and run foreign keys require.
func seedCapability(t *testing.T, pool *db.Pool, ctx context.Context) (workspaceID, capabilityID, userID uuid.UUID) {
	t.Helper()
	suffix := uuid.NewString()[:8]

	var orgID uuid.UUID
	if err := pool.QueryRow(ctx,
		`INSERT INTO organizations (name, slug) VALUES ($1, $2) RETURNING id`,
		"retrain-"+suffix, "retrain-"+suffix).Scan(&orgID); err != nil {
		t.Fatalf("insert organization: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`INSERT INTO workspaces (organization_id, name, slug) VALUES ($1, $2, $3) RETURNING id`,
		orgID, "ws-"+suffix, "ws-"+suffix).Scan(&workspaceID); err != nil {
		t.Fatalf("insert workspace: %v", err)
	}
	var solutionID uuid.UUID
	if err := pool.QueryRow(ctx,
		`INSERT INTO ai_solutions (workspace_id, name, status) VALUES ($1, $2, 'active') RETURNING id`,
		workspaceID, "sol-"+suffix).Scan(&solutionID); err != nil {
		t.Fatalf("insert ai_solution: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`INSERT INTO ai_capabilities (solution_id, name, type) VALUES ($1, $2, 'classification') RETURNING id`,
		solutionID, "cap-"+suffix).Scan(&capabilityID); err != nil {
		t.Fatalf("insert ai_capability: %v", err)
	}
	// approved_by carries an FK to users(id): an approval must name a real user.
	if err := pool.QueryRow(ctx,
		`INSERT INTO users (email, display_name) VALUES ($1, $2) RETURNING id`,
		"retrain-"+suffix+"@example.test", "Retrain Tester").Scan(&userID); err != nil {
		t.Fatalf("insert user: %v", err)
	}

	t.Cleanup(func() {
		c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = pool.Exec(c, `DELETE FROM retraining_runs WHERE workspace_id = $1`, workspaceID)
		_, _ = pool.Exec(c, `DELETE FROM retraining_policies WHERE workspace_id = $1`, workspaceID)
		_, _ = pool.Exec(c, `DELETE FROM workspaces WHERE id = $1`, workspaceID)
		_, _ = pool.Exec(c, `DELETE FROM organizations WHERE id = $1`, orgID)
		_, _ = pool.Exec(c, `DELETE FROM users WHERE id = $1`, userID)
	})
	return workspaceID, capabilityID, userID
}

func basePolicy(wsID, capID uuid.UUID) UpsertPolicyInput {
	in := UpsertPolicyInput{WorkspaceID: wsID, CapabilityID: capID, Enabled: true}
	in.Normalize()
	return in
}

func TestRepo_PolicyUpsertIsIdempotentPerCapability(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	wsID, capID, _ := seedCapability(t, pool, ctx)

	if _, err := r.GetPolicy(ctx, capID); err == nil {
		t.Fatal("expected NOT_FOUND before the policy exists")
	} else if de := domerr.As(err); de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("err = %v, want a not_found domain error", err)
	}

	first, err := r.UpsertPolicy(ctx, basePolicy(wsID, capID))
	if err != nil {
		t.Fatalf("UpsertPolicy: %v", err)
	}
	if first.MinIntervalSeconds != defaultMinIntervalSeconds {
		t.Errorf("min_interval = %ds, want %ds", first.MinIntervalSeconds, defaultMinIntervalSeconds)
	}
	if first.ApprovalMode != ApprovalRequired {
		t.Errorf("approval_mode = %q, want approval_required by default", first.ApprovalMode)
	}

	// A second upsert replaces in place: one policy per capability.
	in := basePolicy(wsID, capID)
	in.ApprovalMode = ApprovalAutomatic
	in.MinIntervalSeconds = 900
	second, err := r.UpsertPolicy(ctx, in)
	if err != nil {
		t.Fatalf("second UpsertPolicy: %v", err)
	}
	if second.ID != first.ID {
		t.Errorf("upsert created a second policy (%s vs %s)", second.ID, first.ID)
	}
	if second.MinIntervalSeconds != 900 || second.ApprovalMode != ApprovalAutomatic {
		t.Errorf("policy not updated: %+v", second)
	}
}

// Intervals round-trip through Postgres `interval` as seconds, not as a parsed
// string — a Go time.Duration never touches the wire.
func TestRepo_IntervalsRoundTripAsSeconds(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	wsID, capID, _ := seedCapability(t, pool, ctx)

	in := basePolicy(wsID, capID)
	in.ScheduleEnabled = true
	secs := int64(7 * 24 * 3600) // every 7 days
	in.ScheduleIntervalSeconds = &secs
	in.MinIntervalSeconds = 3600

	p, err := r.UpsertPolicy(ctx, in)
	if err != nil {
		t.Fatalf("UpsertPolicy: %v", err)
	}
	if p.ScheduleIntervalSeconds == nil || *p.ScheduleIntervalSeconds != secs {
		t.Fatalf("schedule_interval = %v, want %d seconds", p.ScheduleIntervalSeconds, secs)
	}
	if p.MinIntervalSeconds != 3600 {
		t.Errorf("min_interval = %d, want 3600", p.MinIntervalSeconds)
	}
	if got, ok := p.ScheduleInterval(); !ok || got != 7*24*time.Hour {
		t.Errorf("ScheduleInterval() = %v, want 168h", got)
	}
	// Arming the schedule sets the first due time in the future, so enabling a
	// long-dormant policy does not fire immediately.
	if p.NextRunAt == nil || !p.NextRunAt.After(time.Now().UTC()) {
		t.Errorf("next_run_at = %v, want a future instant", p.NextRunAt)
	}

	// A policy with no schedule stores NULL, not zero.
	noSchedule := basePolicy(wsID, capID)
	p2, err := r.UpsertPolicy(ctx, noSchedule)
	if err != nil {
		t.Fatalf("UpsertPolicy: %v", err)
	}
	if p2.ScheduleIntervalSeconds != nil {
		t.Errorf("schedule_interval = %v, want NULL", *p2.ScheduleIntervalSeconds)
	}
}

func TestRepo_ListDuePoliciesRespectsArmingAndTime(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	wsID, capID, _ := seedCapability(t, pool, ctx)

	in := basePolicy(wsID, capID)
	in.ScheduleEnabled = true
	secs := int64(3600)
	in.ScheduleIntervalSeconds = &secs
	p, err := r.UpsertPolicy(ctx, in)
	if err != nil {
		t.Fatalf("UpsertPolicy: %v", err)
	}

	// next_run_at is an hour out, so nothing is due now.
	due, err := r.ListDuePolicies(ctx, time.Now().UTC())
	if err != nil {
		t.Fatalf("ListDuePolicies: %v", err)
	}
	if containsPolicy(due, p.ID) {
		t.Error("a policy due in an hour was reported as due now")
	}

	// Once the clock passes next_run_at it is due.
	due, err = r.ListDuePolicies(ctx, time.Now().UTC().Add(2*time.Hour))
	if err != nil {
		t.Fatalf("ListDuePolicies: %v", err)
	}
	if !containsPolicy(due, p.ID) {
		t.Fatal("an overdue policy was not returned")
	}

	// Deleting disarms: a soft-deleted policy must never fire.
	if err := r.DeletePolicy(ctx, capID); err != nil {
		t.Fatalf("DeletePolicy: %v", err)
	}
	due, err = r.ListDuePolicies(ctx, time.Now().UTC().Add(2*time.Hour))
	if err != nil {
		t.Fatalf("ListDuePolicies: %v", err)
	}
	if containsPolicy(due, p.ID) {
		t.Error("a deleted policy is still scheduled")
	}
	if _, err := r.GetPolicy(ctx, capID); err == nil {
		t.Error("a deleted policy is still readable")
	}
}

func containsPolicy(ps []*Policy, id uuid.UUID) bool {
	for _, p := range ps {
		if p.ID == id {
			return true
		}
	}
	return false
}

func TestRepo_RunLifecycleAndFinishedAt(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	wsID, capID, _ := seedCapability(t, pool, ctx)

	run, err := r.CreateRun(ctx, &Run{WorkspaceID: wsID, CapabilityID: capID, Trigger: TriggerManual})
	if err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	if run.Status != StatusPending || run.StartedAt == nil {
		t.Fatalf("new run = %+v, want pending with started_at", run)
	}
	if run.FinishedAt != nil {
		t.Error("a pending run must not have finished_at")
	}

	// awaiting_approval is not terminal: finished_at stays null.
	run.Status = StatusAwaitingApproval
	run, err = r.UpdateRun(ctx, run)
	if err != nil {
		t.Fatalf("UpdateRun: %v", err)
	}
	if run.FinishedAt != nil {
		t.Error("awaiting_approval is not terminal; finished_at must stay null")
	}

	// Terminal statuses stamp finished_at exactly once.
	run.Status = StatusPromoted
	run, err = r.UpdateRun(ctx, run)
	if err != nil {
		t.Fatalf("UpdateRun: %v", err)
	}
	if run.FinishedAt == nil {
		t.Fatal("a promoted run must record finished_at")
	}
	firstFinish := *run.FinishedAt

	run.Reason = "touched again"
	run, err = r.UpdateRun(ctx, run)
	if err != nil {
		t.Fatalf("UpdateRun: %v", err)
	}
	if !run.FinishedAt.Equal(firstFinish) {
		t.Error("finished_at moved on a second update of an already-terminal run")
	}
}

func TestRepo_HasActiveRunAndCooldownSource(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	wsID, capID, _ := seedCapability(t, pool, ctx)

	if busy, err := r.HasActiveRun(ctx, capID); err != nil || busy {
		t.Fatalf("HasActiveRun = %v, %v; want false", busy, err)
	}
	run, err := r.CreateRun(ctx, &Run{WorkspaceID: wsID, CapabilityID: capID, Trigger: TriggerSchedule})
	if err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	if busy, err := r.HasActiveRun(ctx, capID); err != nil || !busy {
		t.Fatalf("HasActiveRun = %v, %v; want true for a pending run", busy, err)
	}

	// A candidate parked for a human is not "in flight": it must not wedge the
	// capability's automation forever.
	run.Status = StatusAwaitingApproval
	if _, err := r.UpdateRun(ctx, run); err != nil {
		t.Fatalf("UpdateRun: %v", err)
	}
	if busy, err := r.HasActiveRun(ctx, capID); err != nil || busy {
		t.Errorf("HasActiveRun = %v, %v; awaiting_approval must not block new runs", busy, err)
	}

	last, err := r.LastRunAt(ctx, capID)
	if err != nil {
		t.Fatalf("LastRunAt: %v", err)
	}
	if last == nil {
		t.Fatal("LastRunAt = nil, want the run's created_at")
	}
}

// The budget counts automatic promotions only. A promotion a human approved
// carries approved_by and must not consume it.
func TestRepo_CountAutoPromotionsExcludesApproved(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	wsID, capID, userID := seedCapability(t, pool, ctx)

	mkPromoted := func(approver *uuid.UUID) {
		t.Helper()
		run, err := r.CreateRun(ctx, &Run{WorkspaceID: wsID, CapabilityID: capID, Trigger: TriggerSchedule})
		if err != nil {
			t.Fatalf("CreateRun: %v", err)
		}
		run.Status = StatusPromoted
		run.ApprovedBy = approver
		if _, err := r.UpdateRun(ctx, run); err != nil {
			t.Fatalf("UpdateRun: %v", err)
		}
	}

	mkPromoted(nil)     // automatic
	mkPromoted(&userID) // human-approved

	since := time.Now().UTC().Add(-time.Hour)
	n, err := r.CountAutoPromotionsSince(ctx, capID, since)
	if err != nil {
		t.Fatalf("CountAutoPromotionsSince: %v", err)
	}
	if n != 1 {
		t.Errorf("auto promotions = %d, want 1 (the approved one does not count)", n)
	}

	// Outside the window nothing counts.
	n, err = r.CountAutoPromotionsSince(ctx, capID, time.Now().UTC().Add(time.Hour))
	if err != nil {
		t.Fatalf("CountAutoPromotionsSince: %v", err)
	}
	if n != 0 {
		t.Errorf("auto promotions in a future window = %d, want 0", n)
	}
}

func TestRepo_AcceptanceCheckRoundTrip(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	wsID, capID, _ := seedCapability(t, pool, ctx)

	run, err := r.CreateRun(ctx, &Run{WorkspaceID: wsID, CapabilityID: capID, Trigger: TriggerDrift})
	if err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	run.Status = StatusRejected
	run.Reason = "acceptance criteria not met"
	run.AcceptanceCheck = failingCheck()

	if _, err := r.UpdateRun(ctx, run); err != nil {
		t.Fatalf("UpdateRun: %v", err)
	}
	got, err := r.GetRun(ctx, run.ID)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	if got.AcceptanceCheck == nil {
		t.Fatal("acceptance_check did not round trip")
	}
	if got.AcceptanceCheck.Passed {
		t.Error("the failing check came back as passed")
	}
	if len(got.AcceptanceCheck.Checks) != 1 || got.AcceptanceCheck.Checks[0].Metric != "f1" {
		t.Errorf("checks did not round trip: %+v", got.AcceptanceCheck.Checks)
	}

	runs, total, err := r.ListRuns(ctx, RunListParams{CapabilityID: capID})
	if err != nil {
		t.Fatalf("ListRuns: %v", err)
	}
	if total != 1 || len(runs) != 1 {
		t.Errorf("runs = %d, total = %d, want 1/1", len(runs), total)
	}
}

// failingCheck builds an acceptance check with one failing rule.
func failingCheck() *ai_capability.AcceptanceCheck {
	return &ai_capability.AcceptanceCheck{
		Passed: false,
		Checks: []ai_capability.AcceptanceRuleResult{
			{Metric: "f1", Operator: ai_capability.OpGTE, Threshold: 0.8, Passed: false, Reason: "f1 0.4 < 0.8"},
		},
	}
}
