package budget

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/prediction"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// memRepo is an in-memory Repository for the guard tests.
type memRepo struct {
	byID    map[uuid.UUID]*Budget
	byScope map[budgetKey]*Budget
	spend   map[spendKey]Spend
}

func newMemRepo() *memRepo {
	return &memRepo{
		byID:    map[uuid.UUID]*Budget{},
		byScope: map[budgetKey]*Budget{},
		spend:   map[spendKey]Spend{},
	}
}

func (r *memRepo) UpsertBudget(_ context.Context, in UpsertBudgetInput) (*Budget, error) {
	b := &Budget{
		ID: uuid.New(), Scope: in.Scope, CapabilityID: in.CapabilityID, OrgID: in.OrgID,
		Period: "monthly", LimitUSD: in.LimitUSD, LimitTokens: in.LimitTokens, Enabled: in.Enabled,
	}
	r.byID[b.ID] = b
	r.byScope[budgetKey{b.Scope, b.scopeID()}] = b
	return b, nil
}
func (r *memRepo) GetBudget(_ context.Context, id uuid.UUID) (*Budget, error) {
	if b, ok := r.byID[id]; ok {
		return b, nil
	}
	return nil, domerr.New(domerr.CodeNotFound, "not found")
}
func (r *memRepo) ListBudgets(context.Context, uuid.UUID) ([]*Budget, error) { return nil, nil }
func (r *memRepo) DeleteBudget(_ context.Context, id uuid.UUID) error {
	b, ok := r.byID[id]
	if !ok {
		return domerr.New(domerr.CodeNotFound, "not found")
	}
	delete(r.byID, id)
	delete(r.byScope, budgetKey{b.Scope, b.scopeID()})
	return nil
}
func (r *memRepo) GetBudgetByScope(_ context.Context, scope Scope, scopeID uuid.UUID) (*Budget, error) {
	if b, ok := r.byScope[budgetKey{scope, scopeID}]; ok && b.Enabled {
		return b, nil
	}
	return nil, domerr.New(domerr.CodeNotFound, "no budget")
}
func (r *memRepo) AddSpend(_ context.Context, scope Scope, scopeID uuid.UUID, period time.Time, tokens int64, cost float64) error {
	k := spendKey{scope, scopeID, period}
	s := r.spend[k]
	s.Scope, s.ScopeID, s.PeriodStart = scope, scopeID, period
	s.Tokens += tokens
	s.CostUSD += cost
	r.spend[k] = s
	return nil
}
func (r *memRepo) GetSpend(_ context.Context, scope Scope, scopeID uuid.UUID, period time.Time) (Spend, error) {
	if s, ok := r.spend[spendKey{scope, scopeID, period}]; ok {
		return s, nil
	}
	return Spend{Scope: scope, ScopeID: scopeID, PeriodStart: period}, nil
}

type fakeOrg struct {
	orgID uuid.UUID
	err   error
}

func (f fakeOrg) OrgForCapability(context.Context, uuid.UUID) (uuid.UUID, error) {
	return f.orgID, f.err
}

func usd(v float64) *float64 { return &v }
func tok(v int64) *int64     { return &v }

func fixedNow(t time.Time) func() time.Time { return func() time.Time { return t } }

func TestUpsertValidates(t *testing.T) {
	svc := NewService(newMemRepo())
	defer svc.Close()
	capID := uuid.New()
	// No limit set.
	if _, err := svc.UpsertBudget(context.Background(), UpsertBudgetInput{Scope: ScopeCapability, CapabilityID: &capID}); err == nil {
		t.Error("expected rejection when neither limit is set")
	}
	// Org scope with a capability id.
	if _, err := svc.UpsertBudget(context.Background(), UpsertBudgetInput{Scope: ScopeOrg, CapabilityID: &capID, LimitUSD: usd(1)}); err == nil {
		t.Error("expected rejection for org scope carrying capability_id")
	}
}

func TestCheckPassesWithNoBudget(t *testing.T) {
	svc := NewService(newMemRepo())
	defer svc.Close()
	if err := svc.Check(context.Background(), uuid.New()); err != nil {
		t.Errorf("no budget should pass: %v", err)
	}
}

func TestCheckBlocksWhenCostExhausted(t *testing.T) {
	repo := newMemRepo()
	svc := NewService(repo)
	defer svc.Close()
	july := time.Date(2026, 7, 15, 10, 0, 0, 0, time.UTC)
	svc.now = fixedNow(july)

	capID := uuid.New()
	if _, err := svc.UpsertBudget(context.Background(), UpsertBudgetInput{Scope: ScopeCapability, CapabilityID: &capID, LimitUSD: usd(1.0), Enabled: true}); err != nil {
		t.Fatal(err)
	}
	// Pre-load spend past the cap for July.
	_ = repo.AddSpend(context.Background(), ScopeCapability, capID, periodStart(july), 100, 1.5)

	err := svc.Check(context.Background(), capID)
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeRateLimited {
		t.Fatalf("expected 429 rate-limited, got %v", err)
	}
}

func TestBudgetResetsNextPeriod(t *testing.T) {
	repo := newMemRepo()
	svc := NewService(repo)
	defer svc.Close()
	july := time.Date(2026, 7, 15, 10, 0, 0, 0, time.UTC)
	svc.now = fixedNow(july)

	capID := uuid.New()
	_, _ = svc.UpsertBudget(context.Background(), UpsertBudgetInput{Scope: ScopeCapability, CapabilityID: &capID, LimitUSD: usd(1.0), Enabled: true})
	_ = repo.AddSpend(context.Background(), ScopeCapability, capID, periodStart(july), 100, 1.5)

	if err := svc.Check(context.Background(), capID); err == nil {
		t.Fatal("expected block in July")
	}
	// Next month: a fresh period counter starts at zero, so the budget recovers.
	svc.now = fixedNow(time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC))
	if err := svc.Check(context.Background(), capID); err != nil {
		t.Fatalf("budget should reset next month: %v", err)
	}
}

func TestCheckBlocksWhenTokensExhausted(t *testing.T) {
	repo := newMemRepo()
	svc := NewService(repo)
	defer svc.Close()
	now := time.Date(2026, 7, 15, 10, 0, 0, 0, time.UTC)
	svc.now = fixedNow(now)

	capID := uuid.New()
	_, _ = svc.UpsertBudget(context.Background(), UpsertBudgetInput{Scope: ScopeCapability, CapabilityID: &capID, LimitTokens: tok(1000), Enabled: true})
	_ = repo.AddSpend(context.Background(), ScopeCapability, capID, periodStart(now), 1000, 0)

	if err := svc.Check(context.Background(), capID); domerr.As(err) == nil || domerr.As(err).Code != domerr.CodeRateLimited {
		t.Fatalf("expected token budget 429, got %v", err)
	}
}

func TestOrgBudgetEnforced(t *testing.T) {
	repo := newMemRepo()
	svc := NewService(repo)
	defer svc.Close()
	now := time.Date(2026, 7, 15, 10, 0, 0, 0, time.UTC)
	svc.now = fixedNow(now)

	capID := uuid.New()
	orgID := uuid.New()
	svc.SetOrgResolver(fakeOrg{orgID: orgID})
	_, _ = svc.UpsertBudget(context.Background(), UpsertBudgetInput{Scope: ScopeOrg, OrgID: &orgID, LimitUSD: usd(5), Enabled: true})
	_ = repo.AddSpend(context.Background(), ScopeOrg, orgID, periodStart(now), 0, 6)

	if err := svc.Check(context.Background(), capID); domerr.As(err) == nil || domerr.As(err).Code != domerr.CodeRateLimited {
		t.Fatalf("expected org budget 429, got %v", err)
	}
}

func TestRecordAccumulatesDurably(t *testing.T) {
	repo := newMemRepo()
	svc := NewService(repo)
	orgID := uuid.New()
	svc.SetOrgResolver(fakeOrg{orgID: orgID})
	now := time.Date(2026, 7, 15, 10, 0, 0, 0, time.UTC)
	svc.now = fixedNow(now)

	capID := uuid.New()
	svc.Record(capID, prediction.TokenUsage{InputTokens: 10, OutputTokens: 5}, 0.02)
	svc.Record(capID, prediction.TokenUsage{InputTokens: 20, OutputTokens: 10}, 0.04)
	svc.Close() // flushes the async writer

	capSpend, _ := repo.GetSpend(context.Background(), ScopeCapability, capID, periodStart(now))
	if capSpend.Tokens != 45 || capSpend.CostUSD < 0.0599 || capSpend.CostUSD > 0.0601 {
		t.Errorf("capability spend = %+v", capSpend)
	}
	orgSpend, _ := repo.GetSpend(context.Background(), ScopeOrg, orgID, periodStart(now))
	if orgSpend.Tokens != 45 {
		t.Errorf("org spend tokens = %d", orgSpend.Tokens)
	}
}

func TestRecordCapOnlyWhenNoOrg(t *testing.T) {
	repo := newMemRepo()
	svc := NewService(repo)
	// No org resolver: only the capability scope is booked, no panic.
	now := time.Date(2026, 7, 15, 10, 0, 0, 0, time.UTC)
	svc.now = fixedNow(now)
	capID := uuid.New()
	svc.Record(capID, prediction.TokenUsage{InputTokens: 3, OutputTokens: 2}, 0.01)
	svc.Close()

	capSpend, _ := repo.GetSpend(context.Background(), ScopeCapability, capID, periodStart(now))
	if capSpend.Tokens != 5 {
		t.Errorf("capability spend tokens = %d", capSpend.Tokens)
	}
}
