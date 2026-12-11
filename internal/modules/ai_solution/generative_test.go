package ai_solution

import (
	"context"
	"testing"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

func TestEnsureDefaultGenerativeIsIdempotent(t *testing.T) {
	ws := uuid.New()
	s := NewService(newFakeRepo())
	first, err := s.EnsureDefaultGenerative(context.Background(), ws)
	if err != nil {
		t.Fatal(err)
	}
	if !first.IsDefaultGenerative || first.Name != DefaultGenerativeName {
		t.Fatalf("system solution malformed: %+v", first)
	}
	second, err := s.EnsureDefaultGenerative(context.Background(), ws)
	if err != nil {
		t.Fatal(err)
	}
	if second.ID != first.ID {
		t.Fatal("second call must return the same system solution, not create a new one")
	}
}

func TestSystemSolutionIsLocked(t *testing.T) {
	ws := uuid.New()
	s := NewService(newFakeRepo())
	sys, err := s.EnsureDefaultGenerative(context.Background(), ws)
	if err != nil {
		t.Fatal(err)
	}

	rename := "Renamed"
	if _, err := s.Update(context.Background(), sys.ID, UpdateInput{Name: &rename}); domerr.As(err) == nil {
		t.Fatal("renaming the system solution must be refused")
	}
	if err := s.Delete(context.Background(), sys.ID); domerr.As(err) == nil {
		t.Fatal("deleting the system solution must be refused")
	}
	// Lifecycle transitions are refused too (it stays active).
	if _, err := s.Deprecate(context.Background(), sys.ID); domerr.As(err) == nil {
		t.Fatal("deprecating the system solution must be refused")
	}
}

func TestSolutionInWorkspace(t *testing.T) {
	ws := uuid.New()
	s := NewService(newFakeRepo())
	sol, err := s.Create(context.Background(), CreateInput{WorkspaceID: ws, Name: "Fraud"})
	if err != nil {
		t.Fatal(err)
	}
	ok, err := s.SolutionInWorkspace(context.Background(), sol.ID, ws)
	if err != nil || !ok {
		t.Fatalf("want solution in workspace, got ok=%v err=%v", ok, err)
	}
	ok, err = s.SolutionInWorkspace(context.Background(), sol.ID, uuid.New())
	if err != nil || ok {
		t.Fatalf("want solution NOT in other workspace, got ok=%v err=%v", ok, err)
	}
	ok, err = s.SolutionInWorkspace(context.Background(), uuid.New(), ws)
	if err != nil || ok {
		t.Fatalf("missing solution must report false without error, got ok=%v err=%v", ok, err)
	}
}
