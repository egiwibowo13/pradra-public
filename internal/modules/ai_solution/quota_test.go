package ai_solution

import (
	"context"
	"testing"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// stubGuard enforces a fixed max_solutions limit, standing in for
// *subscription.Service in the wiring test (P-190).
type stubGuard struct{ max int }

func (g stubGuard) Check(_ context.Context, _ uuid.UUID, key string, current int) error {
	if key == "max_solutions" && current >= g.max {
		return domerr.New(domerr.CodePlanLimitExceeded, "plan limit reached")
	}
	return nil
}

type stubOrg struct{ org uuid.UUID }

func (s stubOrg) OrgOfWorkspace(_ context.Context, _ uuid.UUID) (uuid.UUID, error) { return s.org, nil }

func TestCreateEnforcesSolutionQuota(t *testing.T) {
	repo := newFakeRepo()
	svc := NewService(repo)
	svc.SetQuotaGuard(stubGuard{max: 1})
	svc.SetOrgResolver(stubOrg{org: uuid.New()})

	ws := uuid.New()
	if _, err := svc.Create(context.Background(), CreateInput{WorkspaceID: ws, Name: "First"}); err != nil {
		t.Fatalf("first solution should succeed: %v", err)
	}
	// max_solutions = 1, one already exists → second is blocked with 403 code.
	_, err := svc.Create(context.Background(), CreateInput{WorkspaceID: ws, Name: "Second"})
	if de := domerr.As(err); de == nil || de.Code != domerr.CodePlanLimitExceeded {
		t.Fatalf("expected CodePlanLimitExceeded on 2nd solution, got %v", err)
	}
}

func TestCreateWithoutGuardSkipsQuota(t *testing.T) {
	svc := NewService(newFakeRepo())
	// no guard wired → no enforcement
	if _, err := svc.Create(context.Background(), CreateInput{WorkspaceID: uuid.New(), Name: "Any"}); err != nil {
		t.Fatalf("create without guard should succeed: %v", err)
	}
}
