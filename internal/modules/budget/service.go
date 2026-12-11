package budget

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/prediction"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// OrgResolver maps a capability to its owning org so an org-scoped budget can be
// enforced from a prediction that only carries a capability id. Implemented in
// main by *modeladapter.Service.OrgForCapability. A capability with no pin yields
// a not-found — org budgets only bind pinned (generative) capabilities.
type OrgResolver interface {
	OrgForCapability(ctx context.Context, capabilityID uuid.UUID) (uuid.UUID, error)
}

// CostMetrics publishes token/cost counters and budget gauges (P-145). Optional.
type CostMetrics interface {
	RecordSpend(capabilityID string, inputTokens, outputTokens int, costUSD float64)
	SetBudget(scope, scopeID string, spentUSD float64, limitUSD *float64)
}

const defaultSpendBuffer = 2048

// Service owns budgets and metered spend. It is the prediction module's
// BudgetGuard: Check is a cheap synchronous gate (in-memory counters, seeded
// lazily from the durable spend table), Record books spend asynchronously off the
// request path (§6.6 buffered-channel-drain pattern).
type Service struct {
	repo    Repository
	orgs    OrgResolver
	metrics CostMetrics
	log     *slog.Logger

	ch   chan spendEvent
	done chan struct{}

	mu        sync.Mutex
	spend     map[spendKey]*counter // in-memory authoritative period counters
	budgets   map[budgetKey]budgetCache
	orgOfCap  map[uuid.UUID]orgCache
	budgetTTL time.Duration
	now       func() time.Time
}

type spendEvent struct {
	capabilityID uuid.UUID
	tokens       int64
	inputTokens  int
	outputTokens int
	cost         float64
}

type spendKey struct {
	scope   Scope
	scopeID uuid.UUID
	period  time.Time
}

type counter struct {
	tokens int64
	cost   float64
}

type budgetKey struct {
	scope   Scope
	scopeID uuid.UUID
}

type budgetCache struct {
	budget  *Budget // nil => known-absent
	fetched time.Time
}

type orgCache struct {
	orgID uuid.UUID
	has   bool
}

// NewService builds a budget Service with an async spend-writer goroutine. Call
// Close at shutdown to flush pending spend.
func NewService(repo Repository) *Service {
	s := &Service{
		repo:      repo,
		log:       slog.Default(),
		ch:        make(chan spendEvent, defaultSpendBuffer),
		done:      make(chan struct{}),
		spend:     map[spendKey]*counter{},
		budgets:   map[budgetKey]budgetCache{},
		orgOfCap:  map[uuid.UUID]orgCache{},
		budgetTTL: 30 * time.Second,
		now:       time.Now,
	}
	go s.drain()
	return s
}

func (s *Service) SetOrgResolver(o OrgResolver) { s.orgs = o }
func (s *Service) SetMetrics(m CostMetrics)     { s.metrics = m }

// SetLogger overrides the default logger.
func (s *Service) SetLogger(l *slog.Logger) {
	if l != nil {
		s.log = l
	}
}

// ── budget CRUD ──────────────────────────────────────────────────────────────

// UpsertBudget creates or replaces the budget for a scope and invalidates the
// cached copy so the next Check sees it.
func (s *Service) UpsertBudget(ctx context.Context, in UpsertBudgetInput) (*Budget, error) {
	if err := in.Validate(); err != nil {
		return nil, err
	}
	b, err := s.repo.UpsertBudget(ctx, in)
	if err != nil {
		return nil, err
	}
	s.invalidateBudget(b.Scope, b.scopeID())
	return b, nil
}

// GetBudget returns one budget.
func (s *Service) GetBudget(ctx context.Context, id uuid.UUID) (*Budget, error) {
	return s.repo.GetBudget(ctx, id)
}

// ListBudgets returns every budget belonging to orgID: the org's own budget
// (if any) plus every capability budget whose capability is pinned to an
// adapter owned by orgID (P-149). Unscoped listing was a cross-tenant read —
// see the http.go route comment.
func (s *Service) ListBudgets(ctx context.Context, orgID uuid.UUID) ([]*Budget, error) {
	return s.repo.ListBudgets(ctx, orgID)
}

// OrgOfBudget resolves the organization a budget belongs to: directly for an
// org-scoped budget, via the capability's adapter pin for a capability-scoped
// one. Used by the HTTP layer to confirm a budget accessed by id actually
// belongs to the org in the request path (P-149) — a cross-org id must answer
// not-found, never the other org's row.
func (s *Service) OrgOfBudget(ctx context.Context, b *Budget) (uuid.UUID, bool) {
	if b.Scope == ScopeOrg && b.OrgID != nil {
		return *b.OrgID, true
	}
	if b.CapabilityID != nil {
		return s.orgFor(ctx, *b.CapabilityID)
	}
	return uuid.UUID{}, false
}

// OrgOfCapability resolves a capability's owning organization via its adapter
// pin, for validating a capability_id supplied in an upsert body against the
// org in the request path (P-149). Returns a not-found domain error when the
// capability has no pin — a capability budget can only be set once the
// capability is pinned to an adapter.
func (s *Service) OrgOfCapability(ctx context.Context, capabilityID uuid.UUID) (uuid.UUID, error) {
	orgID, ok := s.orgFor(ctx, capabilityID)
	if !ok {
		return uuid.UUID{}, domerr.New(domerr.CodeNotFound, "capability has no model adapter pin; cannot resolve its organization")
	}
	return orgID, nil
}

// DeleteBudget removes a budget and invalidates its cache entry.
func (s *Service) DeleteBudget(ctx context.Context, id uuid.UUID) error {
	b, err := s.repo.GetBudget(ctx, id)
	if err != nil {
		return err
	}
	if err := s.repo.DeleteBudget(ctx, id); err != nil {
		return err
	}
	s.invalidateBudget(b.Scope, b.scopeID())
	return nil
}

// Spend returns the current-period spend for a capability (and, when resolvable,
// its org), for a status/reporting endpoint.
func (s *Service) Spend(ctx context.Context, capabilityID uuid.UUID) map[string]Spend {
	period := periodStart(s.now())
	out := map[string]Spend{}
	out["capability"] = s.spendSnapshot(ctx, ScopeCapability, capabilityID, period)
	if orgID, ok := s.orgFor(ctx, capabilityID); ok {
		out["org"] = s.spendSnapshot(ctx, ScopeOrg, orgID, period)
	}
	return out
}

// ── the guard (prediction.BudgetGuard) ───────────────────────────────────────

// Check hard-stops a generative prediction when its capability's or its org's
// monthly budget is already exhausted, returning the standard 429 (rate-limited)
// domain error. Empty/absent budgets pass. The check reads in-memory period
// counters (seeded lazily from the durable table), so it is O(1) after warmup.
func (s *Service) Check(ctx context.Context, capabilityID uuid.UUID) error {
	period := periodStart(s.now())

	if b, ok := s.budgetFor(ctx, ScopeCapability, capabilityID); ok {
		if spent := s.currentSpend(ctx, ScopeCapability, capabilityID, period); b.exceeded(spent) {
			return budgetExceeded("capability")
		}
	}
	if orgID, ok := s.orgFor(ctx, capabilityID); ok {
		if b, ok := s.budgetFor(ctx, ScopeOrg, orgID); ok {
			if spent := s.currentSpend(ctx, ScopeOrg, orgID, period); b.exceeded(spent) {
				return budgetExceeded("org")
			}
		}
	}
	return nil
}

// CheckOrgSpend hard-stops an org-scoped operation (a fine-tune job, P-144) when
// the org's monthly budget is already exhausted, returning the standard 429. It
// reuses the same org budget + in-memory period counter the prediction guard
// uses, so a fine-tune and generative inference draw down one shared org budget.
// An org with no budget passes.
func (s *Service) CheckOrgSpend(ctx context.Context, orgID uuid.UUID) error {
	if orgID == (uuid.UUID{}) {
		return nil
	}
	period := periodStart(s.now())
	if b, ok := s.budgetFor(ctx, ScopeOrg, orgID); ok {
		if spent := s.currentSpend(ctx, ScopeOrg, orgID, period); b.exceeded(spent) {
			return budgetExceeded("org")
		}
	}
	return nil
}

// RecordOrgCost books a USD cost against an org's current-period spend (a
// fine-tune job cost, P-144). It writes synchronously — a fine-tune completion is
// not a hot path — updating both the in-memory counter and the durable table so
// the next CheckOrgSpend sees it. Zero tokens: fine-tune cost is priced in USD,
// not tokens.
func (s *Service) RecordOrgCost(ctx context.Context, orgID uuid.UUID, costUSD float64) {
	if orgID == (uuid.UUID{}) || costUSD <= 0 {
		return
	}
	period := periodStart(s.now())
	s.addSpend(ctx, ScopeOrg, orgID, period, 0, costUSD)
	if s.metrics != nil {
		s.publishBudgetGauge(ctx, ScopeOrg, orgID, period)
	}
}

// Record enqueues one prediction's metered spend without blocking the request.
func (s *Service) Record(capabilityID uuid.UUID, usage prediction.TokenUsage, costUSD float64) {
	ev := spendEvent{
		capabilityID: capabilityID,
		tokens:       int64(usage.Total()),
		inputTokens:  usage.InputTokens,
		outputTokens: usage.OutputTokens,
		cost:         costUSD,
	}
	select {
	case s.ch <- ev:
	default:
		s.log.Warn("budget spend event dropped: buffer full", "capability_id", capabilityID)
	}
}

// Close flushes pending spend and stops the writer.
func (s *Service) Close() {
	close(s.ch)
	<-s.done
}

func (s *Service) drain() {
	defer close(s.done)
	bg := context.Background()
	for ev := range s.ch {
		s.book(bg, ev)
	}
}

// book applies one spend event to memory + the durable table + metrics, for both
// the capability scope and (when resolvable) the org scope.
func (s *Service) book(ctx context.Context, ev spendEvent) {
	period := periodStart(s.now())

	s.addSpend(ctx, ScopeCapability, ev.capabilityID, period, ev.tokens, ev.cost)
	if orgID, ok := s.orgFor(ctx, ev.capabilityID); ok {
		s.addSpend(ctx, ScopeOrg, orgID, period, ev.tokens, ev.cost)
	}

	if s.metrics != nil {
		s.metrics.RecordSpend(ev.capabilityID.String(), ev.inputTokens, ev.outputTokens, ev.cost)
		s.publishBudgetGauge(ctx, ScopeCapability, ev.capabilityID, period)
	}
}

func (s *Service) addSpend(ctx context.Context, scope Scope, scopeID uuid.UUID, period time.Time, tokens int64, cost float64) {
	// In-memory counter (authoritative for the sync check).
	s.mu.Lock()
	key := spendKey{scope, scopeID, period}
	c := s.spend[key]
	if c == nil {
		c = &counter{}
		s.spend[key] = c
	}
	c.tokens += tokens
	c.cost += cost
	s.mu.Unlock()

	// Durable backing (reseeds memory after a restart, powers reporting).
	if err := s.repo.AddSpend(ctx, scope, scopeID, period, tokens, cost); err != nil {
		s.log.Warn("budget spend persist failed", "scope", scope, "err", err)
	}
}

// ── caches ───────────────────────────────────────────────────────────────────

// currentSpend returns the in-memory counter for a scope+period, seeding it from
// the durable table on a cold miss so a restart does not reset enforcement.
func (s *Service) currentSpend(ctx context.Context, scope Scope, scopeID uuid.UUID, period time.Time) Spend {
	key := spendKey{scope, scopeID, period}
	s.mu.Lock()
	c, ok := s.spend[key]
	s.mu.Unlock()
	if ok {
		return Spend{Scope: scope, ScopeID: scopeID, PeriodStart: period, Tokens: c.tokens, CostUSD: c.cost}
	}
	seed, err := s.repo.GetSpend(ctx, scope, scopeID, period)
	if err != nil {
		s.log.Warn("budget spend seed failed; treating as zero", "scope", scope, "err", err)
		seed = Spend{Scope: scope, ScopeID: scopeID, PeriodStart: period}
	}
	s.mu.Lock()
	if _, exists := s.spend[key]; !exists {
		s.spend[key] = &counter{tokens: seed.Tokens, cost: seed.CostUSD}
	}
	c = s.spend[key]
	out := Spend{Scope: scope, ScopeID: scopeID, PeriodStart: period, Tokens: c.tokens, CostUSD: c.cost}
	s.mu.Unlock()
	return out
}

// spendSnapshot reads the durable spend directly (for reporting), independent of
// the in-memory counter.
func (s *Service) spendSnapshot(ctx context.Context, scope Scope, scopeID uuid.UUID, period time.Time) Spend {
	seed, err := s.repo.GetSpend(ctx, scope, scopeID, period)
	if err != nil {
		return Spend{Scope: scope, ScopeID: scopeID, PeriodStart: period}
	}
	return seed
}

// budgetFor returns the enabled budget for a scope, cached with a short TTL.
func (s *Service) budgetFor(ctx context.Context, scope Scope, scopeID uuid.UUID) (*Budget, bool) {
	key := budgetKey{scope, scopeID}
	s.mu.Lock()
	cached, ok := s.budgets[key]
	s.mu.Unlock()
	if ok && s.now().Sub(cached.fetched) < s.budgetTTL {
		return cached.budget, cached.budget != nil
	}
	b, err := s.repo.GetBudgetByScope(ctx, scope, scopeID)
	if err != nil {
		if de := domerr.As(err); de != nil && de.Code == domerr.CodeNotFound {
			s.storeBudget(key, nil)
			return nil, false
		}
		// On a transient error, fail open (do not block predictions on a budget
		// read blip) but do not cache the miss.
		s.log.Warn("budget lookup failed; not enforcing this scope", "scope", scope, "err", err)
		return nil, false
	}
	s.storeBudget(key, b)
	return b, true
}

func (s *Service) storeBudget(key budgetKey, b *Budget) {
	s.mu.Lock()
	s.budgets[key] = budgetCache{budget: b, fetched: s.now()}
	s.mu.Unlock()
}

func (s *Service) invalidateBudget(scope Scope, scopeID uuid.UUID) {
	s.mu.Lock()
	delete(s.budgets, budgetKey{scope, scopeID})
	s.mu.Unlock()
}

// orgFor resolves and permanently caches a capability's org (it never changes).
func (s *Service) orgFor(ctx context.Context, capabilityID uuid.UUID) (uuid.UUID, bool) {
	s.mu.Lock()
	cached, ok := s.orgOfCap[capabilityID]
	s.mu.Unlock()
	if ok {
		return cached.orgID, cached.has
	}
	if s.orgs == nil {
		return uuid.UUID{}, false
	}
	orgID, err := s.orgs.OrgForCapability(ctx, capabilityID)
	entry := orgCache{orgID: orgID, has: err == nil && orgID != (uuid.UUID{})}
	if err != nil {
		if de := domerr.As(err); de == nil || de.Code != domerr.CodeNotFound {
			// A transient error should not be cached as "no org" forever.
			return uuid.UUID{}, false
		}
	}
	s.mu.Lock()
	s.orgOfCap[capabilityID] = entry
	s.mu.Unlock()
	return entry.orgID, entry.has
}

func (s *Service) publishBudgetGauge(ctx context.Context, scope Scope, scopeID uuid.UUID, period time.Time) {
	b, ok := s.budgetFor(ctx, scope, scopeID)
	if !ok {
		return
	}
	spent := s.currentSpend(ctx, scope, scopeID, period)
	s.metrics.SetBudget(string(scope), scopeID.String(), spent.CostUSD, b.LimitUSD)
}

// budgetExceeded is the standard 429 returned when a budget is spent.
func budgetExceeded(scope string) error {
	return domerr.New(domerr.CodeRateLimited,
		"generative "+scope+" budget exhausted for this billing period; it resets at the start of next month")
}
