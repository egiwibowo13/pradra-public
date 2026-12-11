package ai_capability

import (
	"context"
	"testing"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// fakeSolutions is a fake SolutionResolver recording the ensure call.
type fakeSolutions struct {
	defaultID    uuid.UUID
	ensured      int
	workspacesOK map[uuid.UUID]bool // solutionID → belongs to the asked workspace
}

func (f *fakeSolutions) EnsureDefaultGenerative(_ context.Context, _ uuid.UUID) (uuid.UUID, error) {
	f.ensured++
	return f.defaultID, nil
}

func (f *fakeSolutions) SolutionInWorkspace(_ context.Context, solutionID, _ uuid.UUID) (bool, error) {
	return f.workspacesOK[solutionID], nil
}

func TestCreateGenerativeAutoAttachesSystemSolution(t *testing.T) {
	ws := uuid.New()
	sysSol := uuid.New()
	sols := &fakeSolutions{defaultID: sysSol}
	s := NewService(newFakeRepo())
	s.SetSolutionResolver(sols)

	cap, err := s.CreateGenerative(context.Background(), CreateGenerativeInput{
		WorkspaceID: ws,
		Name:        "Ticket Summarizer",
		Type:        TypeSummarization,
		InputFields: []string{"ticket_body"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if cap.SolutionID != sysSol {
		t.Fatalf("want attach to system solution %s, got %s", sysSol, cap.SolutionID)
	}
	if sols.ensured != 1 {
		t.Fatalf("system solution should be resolved once, got %d", sols.ensured)
	}
	// The wizard field became the input contract.
	inputs, _ := cap.InputSchema["inputs"].([]any)
	if len(inputs) != 1 {
		t.Fatalf("want 1 input field, got %v", cap.InputSchema)
	}
}

func TestCreateGenerativeAdvancedOverride(t *testing.T) {
	ws := uuid.New()
	override := uuid.New()
	sols := &fakeSolutions{defaultID: uuid.New(), workspacesOK: map[uuid.UUID]bool{override: true}}
	s := NewService(newFakeRepo())
	s.SetSolutionResolver(sols)

	cap, err := s.CreateGenerative(context.Background(), CreateGenerativeInput{
		WorkspaceID: ws, Name: "Chatbot", Type: TypeTextGeneration, SolutionID: &override,
	})
	if err != nil {
		t.Fatal(err)
	}
	if cap.SolutionID != override {
		t.Fatalf("want override solution %s, got %s", override, cap.SolutionID)
	}
	if sols.ensured != 0 {
		t.Fatal("system solution must not be provisioned when an override is given")
	}
}

func TestCreateGenerativeRejectsOverrideFromOtherWorkspace(t *testing.T) {
	other := uuid.New()
	sols := &fakeSolutions{defaultID: uuid.New(), workspacesOK: map[uuid.UUID]bool{}} // override not in ws
	s := NewService(newFakeRepo())
	s.SetSolutionResolver(sols)

	_, err := s.CreateGenerative(context.Background(), CreateGenerativeInput{
		WorkspaceID: uuid.New(), Name: "X", Type: TypeSummarization, SolutionID: &other,
	})
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeInvalidInput {
		t.Fatalf("want invalid-input for cross-workspace override, got %v", err)
	}
}

func TestCreateGenerativeRejectsClassicType(t *testing.T) {
	sols := &fakeSolutions{defaultID: uuid.New()}
	s := NewService(newFakeRepo())
	s.SetSolutionResolver(sols)
	_, err := s.CreateGenerative(context.Background(), CreateGenerativeInput{
		WorkspaceID: uuid.New(), Name: "X", Type: TypeClassification,
	})
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeInvalidInput {
		t.Fatalf("want invalid-input for classic type, got %v", err)
	}
}

func TestBuildExtractionOutputDefaults(t *testing.T) {
	out := buildOutputSchema(TypeExtraction, nil)
	fields, _ := out["outputs"].([]any)
	if len(fields) != 1 {
		t.Fatalf("extraction with no fields should default to one, got %v", out)
	}
}
