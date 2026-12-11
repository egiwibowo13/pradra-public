package workflow

import (
	"fmt"
	"strconv"
)

// resolveMapping turns a dest→ref map into a concrete map of values, resolving
// each reference against the run context. A missing reference resolves to nil
// (absent), which lets a capability contract's `required` check do its job
// rather than this layer inventing a zero.
func (s *Service) resolveMapping(mapping map[string]string, rc *runContext) map[string]any {
	if len(mapping) == 0 {
		return map[string]any{}
	}
	out := make(map[string]any, len(mapping))
	for dest, ref := range mapping {
		if v, ok := s.resolveRef(ref, rc); ok {
			out[dest] = v
		}
	}
	return out
}

// resolveRef resolves a mapping value. A value not starting with "$" is a
// literal constant; "$trigger.x" reads the trigger payload; "$steps.k.f" reads a
// prior step's output. ok is false when a reference points at something absent.
func (s *Service) resolveRef(ref string, rc *runContext) (any, bool) {
	if !isRef(ref) {
		return ref, true // literal
	}
	if f, ok := parseTriggerRef(ref); ok {
		v, present := rc.trigger[f]
		return v, present
	}
	if k, field, ok := parseStepRef(ref); ok {
		out, present := rc.outputs[k]
		if !present {
			return nil, false
		}
		v, present := out[field]
		return v, present
	}
	return nil, false
}

// evalCondition resolves the left reference and compares it to the literal
// right operand. It is a single comparison, not an expression language.
func (s *Service) evalCondition(c *Condition, rc *runContext) (bool, error) {
	if c == nil {
		return false, fmt.Errorf("missing condition")
	}
	left, ok := s.resolveRef(c.Left, rc)
	if !ok {
		// An absent left operand is not an error for equality checks (it may
		// legitimately be "not equal" to a value); for ordering it cannot be
		// compared.
		switch c.Op {
		case OpEQ:
			return c.Right == nil, nil
		case OpNE:
			return c.Right != nil, nil
		default:
			return false, fmt.Errorf("left operand %q resolved to nothing", c.Left)
		}
	}
	return compare(left, c.Op, c.Right)
}

// compare applies an operator to two values. Ordering operators require both
// sides to be numeric; equality operators fall back to a stringwise comparison
// when the values are not both numbers.
func compare(left any, op Operator, right any) (bool, error) {
	lf, lok := toFloat(left)
	rf, rok := toFloat(right)
	if lok && rok {
		switch op {
		case OpEQ:
			return lf == rf, nil
		case OpNE:
			return lf != rf, nil
		case OpGT:
			return lf > rf, nil
		case OpGTE:
			return lf >= rf, nil
		case OpLT:
			return lf < rf, nil
		case OpLTE:
			return lf <= rf, nil
		}
	}
	switch op {
	case OpEQ:
		return fmt.Sprint(left) == fmt.Sprint(right), nil
	case OpNE:
		return fmt.Sprint(left) != fmt.Sprint(right), nil
	default:
		return false, fmt.Errorf("operator %q needs numeric operands, got %T and %T", op, left, right)
	}
}

// toFloat coerces JSON scalars (float64 from decode, or a numeric string) to a
// float for comparison.
func toFloat(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case string:
		f, err := strconv.ParseFloat(t, 64)
		return f, err == nil
	default:
		return 0, false
	}
}

// truthy interprets a condition step's boolean result.
func truthy(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case float64:
		return t != 0
	case string:
		b, err := strconv.ParseBool(t)
		return err == nil && b
	default:
		return false
	}
}
