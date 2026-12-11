package workflow

import "testing"

func TestToposortLinear(t *testing.T) {
	def := Definition{
		Start: "a",
		Steps: []Step{
			{Key: "a", Type: StepTransform, Next: "b"},
			{Key: "b", Type: StepTransform, Next: "c"},
			{Key: "c", Type: StepTransform},
		},
	}
	order, err := def.toposort()
	if err != nil {
		t.Fatalf("toposort: %v", err)
	}
	pos := map[string]int{}
	for i, k := range order {
		pos[k] = i
	}
	if !(pos["a"] < pos["b"] && pos["b"] < pos["c"]) {
		t.Fatalf("order not forward: %v", order)
	}
}

func TestToposortDetectsCycle(t *testing.T) {
	def := Definition{
		Start: "a",
		Steps: []Step{
			{Key: "a", Type: StepTransform, Next: "b"},
			{Key: "b", Type: StepTransform, Next: "a"}, // back edge
		},
	}
	if _, err := def.toposort(); err == nil {
		t.Fatal("expected a cycle error")
	}
}

func TestToposortConditionBranch(t *testing.T) {
	def := Definition{
		Start: "check",
		Steps: []Step{
			{Key: "check", Type: StepCondition, OnTrue: "yes", OnFalse: "no"},
			{Key: "yes", Type: StepTransform},
			{Key: "no", Type: StepTransform},
		},
	}
	order, err := def.toposort()
	if err != nil {
		t.Fatalf("toposort: %v", err)
	}
	if order[0] != "check" {
		t.Fatalf("condition must sort before its branches: %v", order)
	}
}

func TestParseStepRef(t *testing.T) {
	k, f, ok := parseStepRef("$steps.predict.prediction")
	if !ok || k != "predict" || f != "prediction" {
		t.Fatalf("got %q %q %v", k, f, ok)
	}
	if _, _, ok := parseStepRef("$steps.predict"); ok {
		t.Fatal("a ref without a field must not parse")
	}
	if _, ok := parseTriggerRef("$trigger.asset_id"); !ok {
		t.Fatal("trigger ref should parse")
	}
	if isRef("literal-value") {
		t.Fatal("a bare value is a literal, not a ref")
	}
}
