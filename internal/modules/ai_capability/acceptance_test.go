package ai_capability

import (
	"strings"
	"testing"
)

func TestAcceptanceCriteriaValidate(t *testing.T) {
	cases := []struct {
		name    string
		crit    AcceptanceCriteria
		wantErr string
	}{
		{"empty ok", AcceptanceCriteria{}, ""},
		{"valid rules", AcceptanceCriteria{Rules: []AcceptanceRule{
			{Metric: "accuracy", Operator: OpGTE, Threshold: 0.8},
			{Metric: "rmse", Operator: OpLTE, Threshold: 5},
		}}, ""},
		{"missing metric", AcceptanceCriteria{Rules: []AcceptanceRule{
			{Metric: " ", Operator: OpGTE, Threshold: 0.8},
		}}, "metric is required"},
		{"bad operator", AcceptanceCriteria{Rules: []AcceptanceRule{
			{Metric: "accuracy", Operator: "!=", Threshold: 0.8},
		}}, "operator must be one of"},
	}
	for _, tc := range cases {
		err := tc.crit.Validate()
		if tc.wantErr == "" && err != nil {
			t.Errorf("%s: unexpected error %v", tc.name, err)
		}
		if tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
			t.Errorf("%s: err = %v, want contains %q", tc.name, err, tc.wantErr)
		}
	}
}

func TestAcceptanceCheckPass(t *testing.T) {
	crit := AcceptanceCriteria{Rules: []AcceptanceRule{
		{Metric: "accuracy", Operator: OpGTE, Threshold: 0.8},
		{Metric: "f1", Operator: OpGT, Threshold: 0.7},
	}}
	res := crit.Check(map[string]any{"accuracy": 0.91, "f1": 0.85})
	if !res.Passed {
		t.Fatalf("expected pass, got %+v", res)
	}
	for _, c := range res.Checks {
		if !c.Passed || c.Actual == nil {
			t.Fatalf("check %+v should pass with actual", c)
		}
	}
	if res.FailureReason() != "" {
		t.Fatalf("failure reason should be empty on pass")
	}
}

func TestAcceptanceCheckFailWithReason(t *testing.T) {
	crit := AcceptanceCriteria{Rules: []AcceptanceRule{
		{Metric: "accuracy", Operator: OpGTE, Threshold: 0.95},
	}}
	res := crit.Check(map[string]any{"accuracy": 0.91})
	if res.Passed {
		t.Fatalf("expected fail")
	}
	reason := res.FailureReason()
	if !strings.Contains(reason, "accuracy") || !strings.Contains(reason, "0.95") {
		t.Fatalf("reason %q should name the metric and threshold", reason)
	}
}

func TestAcceptanceCheckMissingMetricFails(t *testing.T) {
	crit := AcceptanceCriteria{Rules: []AcceptanceRule{
		{Metric: "roc_auc", Operator: OpGTE, Threshold: 0.9},
	}}
	res := crit.Check(map[string]any{"accuracy": 0.99})
	if res.Passed {
		t.Fatalf("missing metric should fail")
	}
	if !strings.Contains(res.FailureReason(), "missing") {
		t.Fatalf("reason %q should mention missing metric", res.FailureReason())
	}

	// A null metric (e.g. roc_auc could not be computed) also fails.
	res = crit.Check(map[string]any{"roc_auc": nil})
	if res.Passed {
		t.Fatalf("null metric should fail")
	}
}

func TestAcceptanceCheckOperators(t *testing.T) {
	metrics := map[string]any{"m": 5.0}
	cases := []struct {
		op   AcceptanceOperator
		th   float64
		want bool
	}{
		{OpGTE, 5, true}, {OpGTE, 6, false},
		{OpLTE, 5, true}, {OpLTE, 4, false},
		{OpGT, 4, true}, {OpGT, 5, false},
		{OpLT, 6, true}, {OpLT, 5, false},
		{OpEQ, 5, true}, {OpEQ, 4, false},
	}
	for _, tc := range cases {
		crit := AcceptanceCriteria{Rules: []AcceptanceRule{{Metric: "m", Operator: tc.op, Threshold: tc.th}}}
		if got := crit.Check(metrics).Passed; got != tc.want {
			t.Errorf("m %s %v: passed = %v, want %v", tc.op, tc.th, got, tc.want)
		}
	}
}

func TestAcceptanceCheckEmptyCriteriaPasses(t *testing.T) {
	if !(AcceptanceCriteria{}).Check(map[string]any{}).Passed {
		t.Fatalf("empty criteria must pass")
	}
}

func TestAcceptanceCheckIntegerMetric(t *testing.T) {
	crit := AcceptanceCriteria{Rules: []AcceptanceRule{{Metric: "n", Operator: OpGTE, Threshold: 3}}}
	if !crit.Check(map[string]any{"n": 4}).Passed {
		t.Fatalf("int metric should be comparable")
	}
}
