package ai_capability

import (
	"encoding/json"
	"fmt"
	"strings"
)

// AcceptanceOperator compares a report metric against a threshold.
type AcceptanceOperator string

const (
	OpGTE AcceptanceOperator = ">="
	OpLTE AcceptanceOperator = "<="
	OpGT  AcceptanceOperator = ">"
	OpLT  AcceptanceOperator = "<"
	OpEQ  AcceptanceOperator = "=="
)

// Valid reports whether o is a known operator.
func (o AcceptanceOperator) Valid() bool {
	switch o {
	case OpGTE, OpLTE, OpGT, OpLT, OpEQ:
		return true
	}
	return false
}

// AcceptanceRule is one metric threshold, e.g. accuracy >= 0.8.
type AcceptanceRule struct {
	Metric    string             `json:"metric"`
	Operator  AcceptanceOperator `json:"operator"`
	Threshold float64            `json:"threshold"`
}

// AcceptanceCriteria is the publish gate configuration of a capability. An
// empty rule set means the gate is open (MVP: simple threshold rules only;
// a richer rules engine is post-MVP).
type AcceptanceCriteria struct {
	Rules []AcceptanceRule `json:"rules,omitempty"`
}

// IsEmpty reports whether no rules are configured.
func (c AcceptanceCriteria) IsEmpty() bool { return len(c.Rules) == 0 }

// Validate returns an error describing the first invalid rule.
func (c AcceptanceCriteria) Validate() error {
	for i, r := range c.Rules {
		if strings.TrimSpace(r.Metric) == "" {
			return fmt.Errorf("acceptance_criteria rule %d: metric is required", i)
		}
		if !r.Operator.Valid() {
			return fmt.Errorf("acceptance_criteria rule %d: operator must be one of >=, <=, >, <, ==", i)
		}
	}
	return nil
}

// AcceptanceRuleResult is the outcome of a single rule check.
type AcceptanceRuleResult struct {
	Metric    string             `json:"metric"`
	Operator  AcceptanceOperator `json:"operator"`
	Threshold float64            `json:"threshold"`
	Actual    *float64           `json:"actual,omitempty"`
	Passed    bool               `json:"passed"`
	Reason    string             `json:"reason,omitempty"`
}

// AcceptanceCheck is the aggregate pass/fail result with per-rule detail.
type AcceptanceCheck struct {
	Passed bool                   `json:"passed"`
	Checks []AcceptanceRuleResult `json:"checks"`
}

// FailureReason summarizes the failing rules in one human-readable string.
func (c AcceptanceCheck) FailureReason() string {
	var parts []string
	for _, r := range c.Checks {
		if !r.Passed {
			parts = append(parts, r.Reason)
		}
	}
	return strings.Join(parts, "; ")
}

// Check evaluates the criteria against the metrics section of an evaluation
// report. A missing or non-numeric metric fails its rule with a clear reason.
// Empty criteria pass trivially.
func (c AcceptanceCriteria) Check(metrics map[string]any) AcceptanceCheck {
	out := AcceptanceCheck{Passed: true, Checks: make([]AcceptanceRuleResult, 0, len(c.Rules))}
	for _, rule := range c.Rules {
		res := AcceptanceRuleResult{Metric: rule.Metric, Operator: rule.Operator, Threshold: rule.Threshold}
		val, ok := numericMetric(metrics, rule.Metric)
		switch {
		case !ok:
			res.Passed = false
			res.Reason = fmt.Sprintf("metric %q is missing from the evaluation report", rule.Metric)
		default:
			res.Actual = &val
			res.Passed = compare(val, rule.Operator, rule.Threshold)
			if !res.Passed {
				res.Reason = fmt.Sprintf("%s = %v does not satisfy %s %v", rule.Metric, val, rule.Operator, rule.Threshold)
			}
		}
		if !res.Passed {
			out.Passed = false
		}
		out.Checks = append(out.Checks, res)
	}
	return out
}

// NumericMetric reads a metric out of an evaluation report as a float, and
// reports whether it was present and numeric. It is exported because the
// acceptance gate is not the only reader of a report: retraining (P-083)
// compares a candidate against the active model on the same metric, and the
// two must agree on what counts as a number — a report round-tripped through
// jsonb yields float64, one decoded with json.Number does not.
func NumericMetric(metrics map[string]any, name string) (float64, bool) {
	return numericMetric(metrics, name)
}

func numericMetric(metrics map[string]any, name string) (float64, bool) {
	v, ok := metrics[name]
	if !ok || v == nil {
		return 0, false
	}
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}

func compare(actual float64, op AcceptanceOperator, threshold float64) bool {
	switch op {
	case OpGTE:
		return actual >= threshold
	case OpLTE:
		return actual <= threshold
	case OpGT:
		return actual > threshold
	case OpLT:
		return actual < threshold
	case OpEQ:
		return actual == threshold
	default:
		return false
	}
}
