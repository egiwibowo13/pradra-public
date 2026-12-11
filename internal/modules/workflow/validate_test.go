package workflow

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func TestValidateRejectsCycle(t *testing.T) {
	s := newTestService(newMemRepo(), fakeCaps{cap: numberCap()})
	def := Definition{
		Start: "a",
		Steps: []Step{
			{Key: "a", Type: StepTransform, Next: "b"},
			{Key: "b", Type: StepTransform, Next: "a"},
		},
	}
	if issues := s.validate(context.Background(), def, uuid.New()); len(issues) == 0 {
		t.Fatal("cycle should be rejected")
	}
}

func TestValidateRejectsForwardReference(t *testing.T) {
	cap := numberCap()
	s := newTestService(newMemRepo(), fakeCaps{cap: cap})
	// "predict" maps from a step that runs after it — the output does not exist yet.
	def := Definition{
		Start: "predict",
		Steps: []Step{
			{Key: "predict", Type: StepCapability, CapabilityID: &cap.ID,
				Inputs: map[string]string{"x": "$steps.later.value"}, Next: "later"},
			{Key: "later", Type: StepTransform, Mapping: map[string]string{"value": "1"}},
		},
	}
	issues := s.validate(context.Background(), def, uuid.New())
	if len(issues) == 0 {
		t.Fatal("a reference to a downstream step should be rejected")
	}
}

func TestValidateRejectsUndeclaredTriggerField(t *testing.T) {
	cap := numberCap()
	s := newTestService(newMemRepo(), fakeCaps{cap: cap})
	def := Definition{
		Start:         "predict",
		TriggerInputs: []FieldDecl{{Name: "x", Type: "number"}},
		Steps: []Step{
			{Key: "predict", Type: StepCapability, CapabilityID: &cap.ID,
				Inputs: map[string]string{"x": "$trigger.missing"}},
		},
	}
	issues := s.validate(context.Background(), def, uuid.New())
	if len(issues) == 0 {
		t.Fatal("a reference to an undeclared trigger field should be rejected")
	}
}

func TestValidateAcceptsWellFormed(t *testing.T) {
	cap := numberCap()
	s := newTestService(newMemRepo(), fakeCaps{cap: cap})
	def := Definition{
		Start:         "predict",
		TriggerInputs: []FieldDecl{{Name: "x", Type: "number", Required: true}},
		Steps: []Step{
			{Key: "predict", Type: StepCapability, CapabilityID: &cap.ID,
				Inputs: map[string]string{"x": "$trigger.x"}},
		},
	}
	if issues := s.validate(context.Background(), def, uuid.New()); len(issues) != 0 {
		t.Fatalf("well-formed definition should validate, got %+v", issues)
	}
}
