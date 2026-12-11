package subscription

import (
	"context"
	"testing"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// fakeRepo is an in-memory Repository for service unit tests.
type fakeRepo struct {
	plans   map[uuid.UUID]*Plan
	subs    map[uuid.UUID]*OrgSubscription // keyed by org id
	subUses map[uuid.UUID]int              // plan id -> active sub count
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{
		plans:   map[uuid.UUID]*Plan{},
		subs:    map[uuid.UUID]*OrgSubscription{},
		subUses: map[uuid.UUID]int{},
	}
}

func (f *fakeRepo) addPlan(p *Plan) *Plan {
	if p.ID == (uuid.UUID{}) {
		p.ID = uuid.New()
	}
	if p.Limits == nil {
		p.Limits = Limits{}
	}
	f.plans[p.ID] = p
	return p
}

func (f *fakeRepo) CreatePlan(ctx context.Context, in CreatePlanInput) (*Plan, error) {
	if in.IsDefault {
		for _, p := range f.plans {
			p.IsDefault = false
		}
	}
	return f.addPlan(&Plan{
		Code: in.Code, Name: in.Name, Description: in.Description, Limits: in.Limits,
		IsDefault: in.IsDefault, IsActive: in.IsActive, Prices: in.Prices,
		SortOrder: in.SortOrder,
	}), nil
}

func (f *fakeRepo) GetPlan(ctx context.Context, id uuid.UUID) (*Plan, error) {
	p, ok := f.plans[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "plan not found")
	}
	return p, nil
}

func (f *fakeRepo) GetPlanByCode(ctx context.Context, code string) (*Plan, error) {
	for _, p := range f.plans {
		if p.Code == code {
			return p, nil
		}
	}
	return nil, domerr.New(domerr.CodeNotFound, "plan not found")
}

func (f *fakeRepo) GetDefaultPlan(ctx context.Context) (*Plan, error) {
	for _, p := range f.plans {
		if p.IsDefault {
			return p, nil
		}
	}
	return nil, domerr.New(domerr.CodeNotFound, "no default plan")
}

func (f *fakeRepo) ListPlans(ctx context.Context, includeInactive bool) ([]*Plan, error) {
	var out []*Plan
	for _, p := range f.plans {
		if includeInactive || p.IsActive {
			out = append(out, p)
		}
	}
	return out, nil
}

func (f *fakeRepo) UpdatePlan(ctx context.Context, id uuid.UUID, in UpdatePlanInput) (*Plan, error) {
	p, ok := f.plans[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "plan not found")
	}
	if in.Limits != nil {
		p.Limits = *in.Limits
	}
	if in.IsDefault != nil {
		if *in.IsDefault {
			for _, q := range f.plans {
				q.IsDefault = false
			}
		}
		p.IsDefault = *in.IsDefault
	}
	if in.IsActive != nil {
		p.IsActive = *in.IsActive
	}
	return p, nil
}

func (f *fakeRepo) DeletePlan(ctx context.Context, id uuid.UUID) error {
	delete(f.plans, id)
	return nil
}

func (f *fakeRepo) CountActiveSubsForPlan(ctx context.Context, planID uuid.UUID) (int, error) {
	return f.subUses[planID], nil
}

func (f *fakeRepo) CountByPlan(ctx context.Context) ([]PlanSubCount, error) {
	out := []PlanSubCount{}
	for _, p := range f.plans {
		out = append(out, PlanSubCount{Code: p.Code, Name: p.Name, Count: f.subUses[p.ID]})
	}
	return out, nil
}

func (f *fakeRepo) EnsureDefaultSubscription(ctx context.Context, orgID uuid.UUID) (*OrgSubscription, error) {
	if s, ok := f.subs[orgID]; ok {
		return s, nil
	}
	def, err := f.GetDefaultPlan(ctx)
	if err != nil {
		return nil, err
	}
	s := &OrgSubscription{ID: uuid.New(), OrgID: orgID, PlanID: def.ID, Status: StatusActive}
	f.subs[orgID] = s
	f.subUses[def.ID]++
	return s, nil
}

func (f *fakeRepo) GetOrgSubscription(ctx context.Context, orgID uuid.UUID) (*OrgSubscription, error) {
	s, ok := f.subs[orgID]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "organization has no subscription")
	}
	return s, nil
}

func (f *fakeRepo) ChangePlan(ctx context.Context, orgID, planID uuid.UUID) (*OrgSubscription, error) {
	s, ok := f.subs[orgID]
	if !ok {
		s = &OrgSubscription{ID: uuid.New(), OrgID: orgID, Status: StatusActive}
		f.subs[orgID] = s
	} else {
		f.subUses[s.PlanID]--
	}
	s.PlanID = planID
	f.subUses[planID]++
	return s, nil
}

func i64(v int64) *int64 { return &v }

func TestLimitsValidate(t *testing.T) {
	if err := (Limits{"max_solutions": 3}).validate(); err != nil {
		t.Fatalf("valid limits rejected: %v", err)
	}
	if err := (Limits{"bogus_key": 1}).validate(); err == nil {
		t.Fatal("expected unknown key to be rejected")
	}
	if err := (Limits{"max_solutions": -1}).validate(); err == nil {
		t.Fatal("expected negative limit to be rejected")
	}
}

func TestCheckEnforcesLimit(t *testing.T) {
	repo := newFakeRepo()
	plan := repo.addPlan(&Plan{Code: "regular", Name: "Regular", IsDefault: true, IsActive: true,
		Limits: Limits{"max_solutions": 1, "max_capabilities_per_solution": 3}})
	svc := NewService(repo)
	org := uuid.New()
	if _, err := repo.EnsureDefaultSubscription(context.Background(), org); err != nil {
		t.Fatal(err)
	}
	_ = plan

	// under limit ok
	if err := svc.Check(context.Background(), org, "max_solutions", 0); err != nil {
		t.Fatalf("expected under-limit ok, got %v", err)
	}
	// at limit blocked with the plan-limit code
	err := svc.Check(context.Background(), org, "max_solutions", 1)
	if de := domerr.As(err); de == nil || de.Code != domerr.CodePlanLimitExceeded {
		t.Fatalf("expected CodePlanLimitExceeded, got %v", err)
	}
	// capability limit: 3 allowed, 4th blocked
	if err := svc.Check(context.Background(), org, "max_capabilities_per_solution", 2); err != nil {
		t.Fatalf("expected 3rd capability ok, got %v", err)
	}
	err = svc.Check(context.Background(), org, "max_capabilities_per_solution", 3)
	if de := domerr.As(err); de == nil || de.Code != domerr.CodePlanLimitExceeded {
		t.Fatalf("expected 4th capability blocked, got %v", err)
	}
}

func TestCheckUnlimitedKeyPasses(t *testing.T) {
	repo := newFakeRepo()
	repo.addPlan(&Plan{Code: "enterprise", Name: "Ent", IsDefault: true, IsActive: true, Limits: Limits{}})
	svc := NewService(repo)
	org := uuid.New()
	repo.EnsureDefaultSubscription(context.Background(), org)
	if err := svc.Check(context.Background(), org, "max_solutions", 9999); err != nil {
		t.Fatalf("unlimited plan should not block, got %v", err)
	}
}

func TestCheckFallsBackToDefaultPlan(t *testing.T) {
	repo := newFakeRepo()
	repo.addPlan(&Plan{Code: "regular", Name: "Reg", IsDefault: true, IsActive: true,
		Limits: Limits{"max_workspaces": 1}})
	svc := NewService(repo)
	org := uuid.New() // no subscription created
	err := svc.Check(context.Background(), org, "max_workspaces", 1)
	if de := domerr.As(err); de == nil || de.Code != domerr.CodePlanLimitExceeded {
		t.Fatalf("expected default-plan enforcement, got %v", err)
	}
}

func TestLoweringLimitDoesNotDeleteButBlocksNext(t *testing.T) {
	repo := newFakeRepo()
	plan := repo.addPlan(&Plan{Code: "pro", Name: "Pro", IsDefault: true, IsActive: true,
		Limits: Limits{"max_solutions": 5}})
	svc := NewService(repo)
	org := uuid.New()
	repo.EnsureDefaultSubscription(context.Background(), org)
	// currently 3 solutions, under old limit 5
	if err := svc.Check(context.Background(), org, "max_solutions", 3); err != nil {
		t.Fatalf("expected ok under limit 5, got %v", err)
	}
	// admin lowers limit to 2 — existing 3 are grandfathered, but a 4th create blocks
	plan.Limits = Limits{"max_solutions": 2}
	err := svc.Check(context.Background(), org, "max_solutions", 3)
	if de := domerr.As(err); de == nil || de.Code != domerr.CodePlanLimitExceeded {
		t.Fatalf("expected lowered limit to block next create, got %v", err)
	}
}

func TestChangePlanRefusesInactive(t *testing.T) {
	repo := newFakeRepo()
	repo.addPlan(&Plan{Code: "regular", Name: "Reg", IsDefault: true, IsActive: true})
	dead := repo.addPlan(&Plan{Code: "old", Name: "Old", IsActive: false})
	svc := NewService(repo)
	org := uuid.New()
	repo.EnsureDefaultSubscription(context.Background(), org)
	if _, err := svc.ChangePlan(context.Background(), org, dead.ID, nil); err == nil {
		t.Fatal("expected change to inactive plan to be refused")
	}
}

func TestCreatePlanValidation(t *testing.T) {
	svc := NewService(newFakeRepo())
	if _, err := svc.CreatePlan(context.Background(), CreatePlanInput{Name: "No Code"}); err == nil {
		t.Fatal("expected missing code to be rejected")
	}
	if _, err := svc.CreatePlan(context.Background(), CreatePlanInput{Code: "x", Name: "X",
		Limits: Limits{"nope": 1}}); err == nil {
		t.Fatal("expected bad limit key to be rejected")
	}
	p, err := svc.CreatePlan(context.Background(), CreatePlanInput{Code: "Basic", Name: "Basic",
		Limits: Limits{"max_solutions": 2}, IsActive: true, Prices: []PlanPrice{{Currency: "idr", Amount: 150000}}})
	if err != nil {
		t.Fatalf("valid plan rejected: %v", err)
	}
	if p.Code != "basic" {
		t.Fatalf("code should be lowercased, got %q", p.Code)
	}
	if len(p.Prices) != 1 || p.Prices[0].Currency != "IDR" || p.Prices[0].Amount != 150000 {
		t.Fatalf("price should normalize to IDR 150000, got %+v", p.Prices)
	}
	// Negative amount is rejected.
	if _, err := svc.CreatePlan(context.Background(), CreatePlanInput{Code: "neg", Name: "Neg",
		Prices: []PlanPrice{{Currency: "IDR", Amount: -1}}}); err == nil {
		t.Fatal("expected negative price to be rejected")
	}
}

func i64ToF(v float64) *float64 { return &v }

var _ = i64 // keep helper referenced if unused elsewhere
