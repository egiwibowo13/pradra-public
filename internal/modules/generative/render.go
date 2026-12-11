package generative

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
)

// render substitutes {{field}} placeholders with the request's input values.
// Inputs have already been contract-validated and canonicalized by the
// prediction service (P-089), so a missing placeholder value renders empty
// rather than erroring — the contract's required/optional rules already ran.
//
// Only placeholder holes are filled; the surrounding template text is emitted
// verbatim. User data can therefore never restructure the prompt (injection
// separation): it lands inside a hole, it does not become template syntax.
func render(template string, inputs map[string]any) string {
	return placeholderRe.ReplaceAllStringFunc(template, func(match string) string {
		sub := placeholderRe.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		v, ok := inputs[sub[1]]
		if !ok || v == nil {
			return ""
		}
		return stringify(v)
	})
}

func stringify(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case json.Number:
		return t.String()
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprintf("%v", v)
		}
		return strings.Trim(string(b), `"`)
	}
}

// extractionOutcome is the result of validating an extraction model's raw text
// against the capability output contract.
type extractionOutcome struct {
	// Fields is one entry per declared output field: the coerced value, or nil
	// when the model omitted it or produced a value that does not fit the type.
	// A field is NEVER guessed — an invalid value becomes an explicit null.
	Fields map[string]any
	// Unparseable is true when the model output was not JSON at all; the caller
	// returns a structured error rather than a bag of nulls.
	Unparseable bool
}

// validateExtraction parses an extraction model's raw output as JSON and checks
// each declared output field against its declared type. Missing or ill-typed
// fields become explicit nulls; the whole thing being non-JSON is surfaced so
// the handler returns a structured error, never a guessed field.
func validateExtraction(raw string, outputSchema map[string]any) extractionOutcome {
	var parsed map[string]any
	if err := json.Unmarshal([]byte(extractJSONObject(raw)), &parsed); err != nil {
		return extractionOutcome{Unparseable: true}
	}
	fields := ai_capability.InputFields(map[string]any{"inputs": outputSchema["outputs"]})
	out := map[string]any{}
	for _, f := range fields {
		v, ok := parsed[f.Name]
		if !ok || v == nil {
			out[f.Name] = nil
			continue
		}
		coerced, ok := coerceOutput(f.Type, v)
		if !ok {
			// Ill-typed value: explicit null, never the raw guess.
			out[f.Name] = nil
			continue
		}
		out[f.Name] = coerced
	}
	return extractionOutcome{Fields: out}
}

// extractJSONObject trims a model's reply down to the outermost {...} so a reply
// wrapped in prose or a ```json fence still parses. Returns the input unchanged
// when no object braces are present (so json.Unmarshal fails and the caller
// reports unparseable).
func extractJSONObject(s string) string {
	start := strings.Index(s, "{")
	end := strings.LastIndex(s, "}")
	if start < 0 || end < start {
		return s
	}
	return s[start : end+1]
}

// coerceOutput checks a JSON value against a declared contract type, returning
// the coerced value and whether it fit. It is deliberately strict: a value that
// does not match becomes a null upstream, not a coerced guess.
func coerceOutput(t ai_capability.FieldType, v any) (any, bool) {
	switch t {
	case ai_capability.FieldString, ai_capability.FieldText, ai_capability.FieldCategory:
		s, ok := v.(string)
		return s, ok
	case ai_capability.FieldBoolean, ai_capability.FieldBool:
		b, ok := v.(bool)
		return b, ok
	case ai_capability.FieldNumber, ai_capability.FieldFloat, ai_capability.FieldDouble,
		ai_capability.FieldDecimal, ai_capability.FieldInteger, ai_capability.FieldInt:
		switch n := v.(type) {
		case float64:
			return n, true
		case json.Number:
			f, err := n.Float64()
			return f, err == nil
		default:
			return nil, false
		}
	default:
		// Untyped or temporal: accept the value as-is (string form). Temporal
		// canonicalization for outputs is out of scope for P-141.
		return v, true
	}
}
