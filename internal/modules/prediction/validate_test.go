package prediction

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
)

func schemaWith(fields ...map[string]any) map[string]any {
	raw := make([]any, 0, len(fields))
	for _, f := range fields {
		raw = append(raw, f)
	}
	return map[string]any{"inputs": raw}
}

func TestCoerceInputs_TemporalCanonicalized(t *testing.T) {
	schema := schemaWith(map[string]any{"name": "signup_date", "type": "date", "required": true})

	// Every accepted layout collapses to the one form the runtime will parse.
	for _, raw := range []string{
		"2024-03-01",
		"2024-03-01T00:00:00Z",
		"2024-03-01T00:00:00",
		"2024-03-01 00:00:00",
		"2024-03-01T07:00:00+07:00",
	} {
		out, errs := coerceInputs(schema, map[string]any{"signup_date": raw})
		if len(errs) > 0 {
			t.Fatalf("coerceInputs(%q) errors = %+v", raw, errs)
		}
		if out["signup_date"] != "2024-03-01T00:00:00Z" {
			t.Errorf("coerceInputs(%q) = %q, want canonical RFC3339 UTC", raw, out["signup_date"])
		}
	}
}

func TestCoerceInputs_DoesNotMutateCaller(t *testing.T) {
	schema := schemaWith(map[string]any{"name": "ts", "type": "datetime", "required": true})
	in := map[string]any{"ts": "2024-03-01"}
	out, errs := coerceInputs(schema, in)
	if len(errs) > 0 {
		t.Fatalf("errors = %+v", errs)
	}
	if in["ts"] != "2024-03-01" {
		t.Errorf("caller's map was mutated: %v", in["ts"])
	}
	if out["ts"] == in["ts"] {
		t.Error("output was not canonicalized")
	}
}

// The whole point of phase 1: a bad datetime is a contract error (422), not a
// 400 surfaced later by the Python runtime.
func TestCoerceInputs_TemporalRejected(t *testing.T) {
	schema := schemaWith(map[string]any{"name": "signup_date", "type": "date", "required": true})
	cases := []struct {
		name  string
		value any
	}{
		{"garbage", "hello"},
		{"ambiguous format", "01/03/2024"},
		{"epoch seconds", "1709289000"},
		{"number not string", 1709289000.0},
		{"boolean", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, errs := coerceInputs(schema, map[string]any{"signup_date": tc.value})
			if len(errs) != 1 {
				t.Fatalf("errors = %+v, want exactly one", errs)
			}
			if errs[0].Field != "inputs.signup_date" {
				t.Errorf("field = %q", errs[0].Field)
			}
		})
	}
}

func TestCoerceInputs_AllTemporalAliases(t *testing.T) {
	for _, typ := range []string{"date", "datetime", "timestamp"} {
		schema := schemaWith(map[string]any{"name": "t", "type": typ, "required": true})
		out, errs := coerceInputs(schema, map[string]any{"t": "2024-03-01"})
		if len(errs) > 0 {
			t.Fatalf("type %q: errors = %+v", typ, errs)
		}
		if out["t"] != "2024-03-01T00:00:00Z" {
			t.Errorf("type %q: %v", typ, out["t"])
		}
	}
}

// Untyped fields stay lenient: contracts written before types were enforced
// must keep serving.
func TestCoerceInputs_UntypedAcceptsAnything(t *testing.T) {
	schema := schemaWith(map[string]any{"name": "whatever", "type": "", "required": true})
	for _, v := range []any{"hello", 1.0, true, map[string]any{"a": 1}} {
		out, errs := coerceInputs(schema, map[string]any{"whatever": v})
		if len(errs) > 0 {
			t.Errorf("value %v rejected: %+v", v, errs)
		}
		if out["whatever"] == nil {
			t.Errorf("value %v dropped", v)
		}
	}
}

// A type the save-time whitelist would reject must not start failing requests
// for an already-deployed capability.
func TestCoerceInputs_UnknownDeclaredTypeAcceptedAtRequestTime(t *testing.T) {
	schema := schemaWith(map[string]any{"name": "v", "type": "vector", "required": true})
	_, errs := coerceInputs(schema, map[string]any{"v": []any{1.0, 2.0}})
	if len(errs) > 0 {
		t.Errorf("unknown declared type rejected at request time: %+v", errs)
	}
}

// Source columns of a derived feature are not declared inputs; they must pass
// through untouched so the runtime can compute the transform (P-088).
func TestCoerceInputs_UndeclaredFieldsPassThrough(t *testing.T) {
	schema := schemaWith(map[string]any{"name": "age", "type": "number", "required": true})
	out, errs := coerceInputs(schema, map[string]any{"age": 42.0, "signup_date": "2024-03-01"})
	if len(errs) > 0 {
		t.Fatalf("errors = %+v", errs)
	}
	if out["signup_date"] != "2024-03-01" {
		t.Errorf("undeclared field was altered or dropped: %v", out["signup_date"])
	}
}

func TestCoerceInputs_ExistingTypesUnchanged(t *testing.T) {
	schema := schemaWith(
		map[string]any{"name": "s", "type": "string", "required": true},
		map[string]any{"name": "n", "type": "number", "required": true},
		map[string]any{"name": "i", "type": "integer", "required": true},
		map[string]any{"name": "b", "type": "boolean", "required": true},
	)
	if _, errs := coerceInputs(schema, map[string]any{"s": "x", "n": 1.5, "i": 3.0, "b": true}); len(errs) > 0 {
		t.Fatalf("valid request rejected: %+v", errs)
	}
	_, errs := coerceInputs(schema, map[string]any{"s": 1.0, "n": "x", "i": 1.5, "b": "yes"})
	if len(errs) != 4 {
		t.Fatalf("errors = %+v, want 4", errs)
	}
}

// The canonical value, not the caller's, is what reaches the runtime — so what
// prediction history records is what the model actually saw.
func TestPredict_ForwardsCanonicalTemporalToRuntime(t *testing.T) {
	pred := &echoPredictor{}
	svc := NewService()
	svc.SetCapabilitySource(&fakeCaps{cap: &ai_capability.Capability{
		InputSchema: schemaWith(map[string]any{"name": "signup_date", "type": "date", "required": true}),
	}})
	svc.SetPredictor(pred)
	capID := uuid.New()
	if err := svc.Register(context.Background(), capID, uuid.New(), "/api/v1/predict/"+capID.String(), "a.bin"); err != nil {
		t.Fatalf("Register: %v", err)
	}

	resp, err := svc.Predict(context.Background(), capID, map[string]any{"signup_date": "2024-03-01 00:00:00"}, nil)
	if err != nil {
		t.Fatalf("Predict: %v", err)
	}
	if resp.Outputs["signup_date"] != "2024-03-01T00:00:00Z" {
		t.Errorf("runtime saw %v, want canonical RFC3339", resp.Outputs["signup_date"])
	}
}

func TestPredict_BadTemporalIs422(t *testing.T) {
	svc := NewService()
	svc.SetCapabilitySource(&fakeCaps{cap: &ai_capability.Capability{
		InputSchema: schemaWith(map[string]any{"name": "signup_date", "type": "date", "required": true}),
	}})
	svc.SetPredictor(&echoPredictor{})
	capID := uuid.New()
	if err := svc.Register(context.Background(), capID, uuid.New(), "/api/v1/predict/"+capID.String(), "a.bin"); err != nil {
		t.Fatalf("Register: %v", err)
	}

	_, err := svc.Predict(context.Background(), capID, map[string]any{"signup_date": "hello"}, nil)
	var ve *ValidationError
	if err == nil || !errors.As(err, &ve) {
		t.Fatalf("err = %v, want *ValidationError", err)
	}
	if len(ve.Details) != 1 || !strings.Contains(ve.Details[0].Issue, "datetime") {
		t.Errorf("details = %+v", ve.Details)
	}
}
