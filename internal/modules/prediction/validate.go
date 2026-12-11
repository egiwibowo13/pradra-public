package prediction

import (
	"math"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	"github.com/aiforge/aiforge/internal/pkg/temporal"
)

// coerceInputs checks a request's inputs against the capability's declared
// contract fields and returns a copy with temporal fields canonicalized to
// RFC3339 UTC (P-089). An empty error slice means the request is valid.
//
// Fields not declared in the contract are ignored: a derived feature's source
// column may legitimately be sent without being an input the model consumes
// directly (P-088).
//
// Canonicalizing here — at the API boundary, once — means the runtime always
// sees one datetime format regardless of which accepted layout the client
// sent, so a derived feature like days_since(reference_time, signup_date)
// parses the same value whichever way the caller wrote it.
//
// The coercion is deliberately narrow: parse, validate, re-render. There is no
// arithmetic, no templating, no expression evaluation. Deriving new values is
// the feature set's job (P-088), not the contract's — the same reasoning that
// keeps the transform grammar whitelist-only. The returned map is a fresh copy;
// the caller's map is never mutated.
func coerceInputs(inputSchema map[string]any, inputs map[string]any) (map[string]any, []FieldError) {
	fields := ai_capability.InputFields(inputSchema)

	out := make(map[string]any, len(inputs))
	for k, v := range inputs {
		out[k] = v
	}

	var errs []FieldError
	for _, f := range fields {
		v, present := out[f.Name]
		if !present || v == nil {
			if f.Required {
				errs = append(errs, FieldError{Field: "inputs." + f.Name, Issue: "is required"})
			}
			continue
		}
		if issue := checkType(f.Type, v); issue != "" {
			errs = append(errs, FieldError{Field: "inputs." + f.Name, Issue: issue})
			continue
		}
		if f.Type.IsTemporal() {
			canonical, err := temporal.Canonical(v.(string))
			if err != nil {
				// checkType already parsed it, so this cannot normally fail;
				// surface it as a field error rather than panicking on a type
				// assertion or silently forwarding an unparsed value.
				errs = append(errs, FieldError{Field: "inputs." + f.Name, Issue: err.Error()})
				continue
			}
			out[f.Name] = canonical
		}
	}
	return out, errs
}

// checkType returns an issue string when v does not match the declared contract
// type, or "" when it matches. Unknown declared types are rejected when the
// capability is saved (ai_capability.ValidateInputTypes), not here — see the
// comment there. JSON numbers decode to float64, so integer is an integral
// float64.
func checkType(typ ai_capability.FieldType, v any) string {
	switch typ {
	case ai_capability.FieldString, ai_capability.FieldText, ai_capability.FieldCategory:
		if _, ok := v.(string); !ok {
			return "must be a string"
		}
	case ai_capability.FieldNumber, ai_capability.FieldFloat, ai_capability.FieldDouble, ai_capability.FieldDecimal:
		if _, ok := v.(float64); !ok {
			return "must be a number"
		}
	case ai_capability.FieldInteger, ai_capability.FieldInt:
		f, ok := v.(float64)
		if !ok {
			return "must be an integer"
		}
		if f != math.Trunc(f) {
			return "must be an integer"
		}
	case ai_capability.FieldBoolean, ai_capability.FieldBool:
		if _, ok := v.(bool); !ok {
			return "must be a boolean"
		}
	case ai_capability.FieldDate, ai_capability.FieldDatetime, ai_capability.FieldTimestamp:
		s, ok := v.(string)
		if !ok {
			return "must be a datetime string"
		}
		if _, err := temporal.Parse(s); err != nil {
			return "must be a datetime in one of: " + layoutHint()
		}
	case ai_capability.FieldUntyped:
		// Untyped field: accept any value.
	default:
		// A type the save-time whitelist would have rejected. Accept rather
		// than start failing requests for a capability that is already
		// deployed; the next save of that contract will reject it.
	}
	return ""
}

// layoutHint renders the accepted datetime layouts for an error message.
func layoutHint() string {
	hint := ""
	for i, l := range temporal.Layouts {
		if i > 0 {
			hint += ", "
		}
		hint += l
	}
	return hint
}
