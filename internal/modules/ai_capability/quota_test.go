package ai_capability

import (
	"context"
	"testing"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

type stubGuard struct{ max int }

func (g stubGuard) Check(_ context.Context, _ uuid.UUID, key string, current int) error {
	if key == "max_capabilities_per_solution" && current >= g.max {
		return domerr.New(domerr.CodePlanLimitExceeded, "plan limit reached")
	}
	return nil
}

type stubOrg struct{ org uuid.UUID }

func (s stubOrg) OrgOfSolution(_ context.Context, _ uuid.UUID) (uuid.UUID, error) { return s.org, nil }

func TestCreateEnforcesCapabilityQuota(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo()
	svc := NewService(repo)
	svc.SetQuotaGuard(stubGuard{max: 3})
	svc.SetOrgResolver(stubOrg{org: uuid.New()})

	sol := uuid.New()
	for _, name := range []string{"c1", "c2", "c3"} {
		if _, err := svc.Create(ctx, CreateInput{SolutionID: sol, Name: name, Type: TypeClassification}); err != nil {
			t.Fatalf("capability %s should succeed: %v", name, err)
		}
	}
	// 4th capability in the same solution → blocked with 403 code.
	_, err := svc.Create(ctx, CreateInput{SolutionID: sol, Name: "c4", Type: TypeClassification})
	if de := domerr.As(err); de == nil || de.Code != domerr.CodePlanLimitExceeded {
		t.Fatalf("expected CodePlanLimitExceeded on 4th capability, got %v", err)
	}

	// A different solution has its own count — first capability there passes.
	if _, err := svc.Create(ctx, CreateInput{SolutionID: uuid.New(), Name: "c1", Type: TypeClassification}); err != nil {
		t.Fatalf("first capability in a new solution should succeed: %v", err)
	}
}
