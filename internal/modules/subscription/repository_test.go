package subscription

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
		t.Skip("AIFORGE_DB_DSN not set; skipping subscription repository integration test")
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

func seedOrg(t *testing.T, pool *db.Pool, ctx context.Context) uuid.UUID {
	t.Helper()
	suffix := uuid.NewString()[:8]
	var orgID uuid.UUID
	if err := pool.QueryRow(ctx,
		`INSERT INTO organizations (name, slug) VALUES ($1, $2) RETURNING id`,
		"sub-"+suffix, "sub-"+suffix).Scan(&orgID); err != nil {
		t.Fatalf("insert organization: %v", err)
	}
	return orgID
}

// TestRepoPlanAndSubscription exercises the plan catalog, single-default
// invariant, auto-subscribe, and change-plan against a real Postgres. Verifies
// the migration 0037 seed shipped a default plan too.
func TestRepoPlanAndSubscription(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	repo := NewRepository(pool)

	// The seed (migration 0037) must have installed exactly one default plan.
	def, err := repo.GetDefaultPlan(ctx)
	if err != nil {
		t.Fatalf("GetDefaultPlan (seed): %v", err)
	}
	if def.Code != "regular" {
		t.Fatalf("expected seeded default plan 'regular', got %q", def.Code)
	}

	// Creating a new default flips the old one off (partial unique index).
	code := "itest-" + uuid.NewString()[:8]
	p, err := repo.CreatePlan(ctx, CreatePlanInput{
		Code: code, Name: "Integration", Limits: Limits{"max_solutions": 2}, IsDefault: true, IsActive: true,
	})
	if err != nil {
		t.Fatalf("CreatePlan default: %v", err)
	}
	t.Cleanup(func() { _ = repo.DeletePlan(context.Background(), p.ID) })
	newDef, err := repo.GetDefaultPlan(ctx)
	if err != nil || newDef.ID != p.ID {
		t.Fatalf("new plan should be the only default, got %v (err %v)", newDef, err)
	}
	// Restore 'regular' as default so we don't leave the seed broken.
	restore := true
	t.Cleanup(func() {
		_, _ = repo.UpdatePlan(context.Background(), def.ID, UpdatePlanInput{IsDefault: &restore})
	})

	// Auto-subscribe is idempotent and lands on the current default plan.
	org := seedOrg(t, pool, ctx)
	s1, err := repo.EnsureDefaultSubscription(ctx, org)
	if err != nil {
		t.Fatalf("EnsureDefaultSubscription: %v", err)
	}
	if s1.PlanID != p.ID {
		t.Fatalf("expected subscription on new default %v, got %v", p.ID, s1.PlanID)
	}
	s2, err := repo.EnsureDefaultSubscription(ctx, org)
	if err != nil || s2.ID != s1.ID {
		t.Fatalf("EnsureDefaultSubscription not idempotent: %v / %v", s1.ID, s2.ID)
	}

	// A second create for the same org must not violate the one-per-org index —
	// EnsureDefault returns the existing row, and the DB blocks a dup insert.
	if _, err := pool.Exec(ctx,
		`INSERT INTO org_subscriptions (org_id, plan_id) VALUES ($1, $2)`, org, p.ID); err == nil {
		t.Fatal("expected one-subscription-per-org unique index to block a second insert")
	}

	// ChangePlan moves the org onto another plan.
	other, err := repo.CreatePlan(ctx, CreatePlanInput{
		Code: "itest2-" + uuid.NewString()[:8], Name: "Other", IsActive: true, Limits: Limits{},
	})
	if err != nil {
		t.Fatalf("CreatePlan other: %v", err)
	}
	t.Cleanup(func() { _ = repo.DeletePlan(context.Background(), other.ID) })
	changed, err := repo.ChangePlan(ctx, org, other.ID)
	if err != nil || changed.PlanID != other.ID {
		t.Fatalf("ChangePlan: %v (plan %v)", err, changed)
	}

	// DeletePlan is refused by service while the org still subscribes.
	svc := NewService(repo)
	if err := svc.DeletePlan(ctx, other.ID); err == nil {
		t.Fatal("expected DeletePlan to refuse a plan with active subscribers")
	} else if de := domerr.As(err); de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("expected conflict, got %v", err)
	}

	// Move org back off `other` so the cleanup can delete it.
	if _, err := repo.ChangePlan(ctx, org, p.ID); err != nil {
		t.Fatalf("ChangePlan back: %v", err)
	}
	// Soft-delete the org subscription so cleanup of plans isn't FK-blocked.
	_, _ = pool.Exec(ctx, `UPDATE org_subscriptions SET deleted_at = now() WHERE org_id = $1`, org)
}

// TestRepoPlanPricesRoundTrip proves per-currency plan prices (P-195) persist,
// load, replace, and clear against a real Postgres (migration 0048).
func TestRepoPlanPricesRoundTrip(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	repo := NewRepository(pool)

	p, err := repo.CreatePlan(ctx, CreatePlanInput{
		Code: "itest-price-" + uuid.NewString()[:8], Name: "Priced", IsActive: true, Limits: Limits{},
		Prices: []PlanPrice{{Currency: "IDR", Amount: 150000}, {Currency: "USD", Amount: 12}},
	})
	if err != nil {
		t.Fatalf("CreatePlan with prices: %v", err)
	}
	t.Cleanup(func() { _ = repo.DeletePlan(context.Background(), p.ID) })
	if len(p.Prices) != 2 {
		t.Fatalf("want 2 prices back from create, got %+v", p.Prices)
	}

	// Reload proves persistence (not just the in-memory echo).
	got, err := repo.GetPlan(ctx, p.ID)
	if err != nil {
		t.Fatalf("GetPlan: %v", err)
	}
	byCur := map[string]float64{}
	for _, pr := range got.Prices {
		byCur[pr.Currency] = pr.Amount
	}
	if byCur["IDR"] != 150000 || byCur["USD"] != 12 {
		t.Fatalf("prices did not round-trip: %+v", got.Prices)
	}

	// Update replaces the set: keep USD, change IDR.
	newPrices := []PlanPrice{{Currency: "IDR", Amount: 200000}, {Currency: "USD", Amount: 12}}
	upd, err := repo.UpdatePlan(ctx, p.ID, UpdatePlanInput{Prices: &newPrices})
	if err != nil {
		t.Fatalf("UpdatePlan prices: %v", err)
	}
	for _, pr := range upd.Prices {
		if pr.Currency == "IDR" && pr.Amount != 200000 {
			t.Fatalf("IDR price not replaced, got %v", pr.Amount)
		}
	}

	// A non-nil empty slice clears all prices.
	empty := []PlanPrice{}
	cleared, err := repo.UpdatePlan(ctx, p.ID, UpdatePlanInput{Prices: &empty})
	if err != nil {
		t.Fatalf("UpdatePlan clear: %v", err)
	}
	if len(cleared.Prices) != 0 {
		t.Fatalf("want prices cleared, got %+v", cleared.Prices)
	}
}
