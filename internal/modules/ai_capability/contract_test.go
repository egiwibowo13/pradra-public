package ai_capability

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

func inputSchema(fields ...map[string]any) map[string]any {
	raw := make([]any, 0, len(fields))
	for _, f := range fields {
		raw = append(raw, f)
	}
	return map[string]any{"inputs": raw}
}

func TestInputFieldsRequiredByDefault(t *testing.T) {
	fields := InputFields(inputSchema(
		map[string]any{"name": "a", "type": "number"},
		map[string]any{"name": "b", "type": "string", "required": false},
		map[string]any{"name": "c", "type": "DATE"},
		map[string]any{"name": "  ", "type": "number"}, // skipped: no name
		map[string]any{"type": "number"},               // skipped: no name
	))
	if len(fields) != 3 {
		t.Fatalf("fields = %+v, want 3", fields)
	}
	if !fields[0].Required {
		t.Error("a should default to required")
	}
	if fields[1].Required {
		t.Error("b was declared required:false")
	}
	if fields[2].Type != FieldDate {
		t.Errorf("type = %q, want lowercased date", fields[2].Type)
	}
}

func TestInputFieldsNoInputsKey(t *testing.T) {
	if got := InputFields(map[string]any{}); got != nil {
		t.Errorf("InputFields = %+v, want nil", got)
	}
}

func TestValidateInputTypesAcceptsKnown(t *testing.T) {
	known := []string{
		"string", "text", "category",
		"number", "float", "double", "decimal",
		"integer", "int", "boolean", "bool",
		"date", "datetime", "timestamp",
	}
	for _, typ := range known {
		schema := inputSchema(map[string]any{"name": "f", "type": typ})
		if details := ValidateInputTypes(schema); len(details) > 0 {
			t.Errorf("type %q rejected: %+v", typ, details)
		}
	}
}

// Phase 1's teeth: an unrecognized declared type is a configuration error,
// caught when the capability is saved.
func TestValidateInputTypesRejectsUnknown(t *testing.T) {
	schema := inputSchema(
		map[string]any{"name": "ok", "type": "number"},
		map[string]any{"name": "bad", "type": "vector"},
	)
	details := ValidateInputTypes(schema)
	if len(details) != 1 {
		t.Fatalf("details = %+v, want 1", details)
	}
	if details[0].Field != "input_schema.inputs[1].type" {
		t.Errorf("field = %q", details[0].Field)
	}
	if !strings.Contains(details[0].Issue, "vector") || !strings.Contains(details[0].Issue, "datetime") {
		t.Errorf("issue should name the bad type and list allowed ones: %q", details[0].Issue)
	}
}

func TestFieldTypeIsTemporal(t *testing.T) {
	for _, typ := range []FieldType{FieldDate, FieldDatetime, FieldTimestamp} {
		if !typ.IsTemporal() {
			t.Errorf("%q should be temporal", typ)
		}
	}
	for _, typ := range []FieldType{FieldString, FieldNumber, FieldBoolean, FieldUntyped} {
		if typ.IsTemporal() {
			t.Errorf("%q should not be temporal", typ)
		}
	}
}

// The empty type stays valid so the request-time validator keeps accepting
// contracts written straight to the database; ValidateContract is what forbids
// it on save.
func TestUntypedIsValidButNotSaveable(t *testing.T) {
	if !FieldUntyped.Valid() {
		t.Error("FieldUntyped should be Valid for request-time leniency")
	}
	if details := ValidateInputTypes(inputSchema(map[string]any{"name": "f", "type": ""})); len(details) > 0 {
		t.Errorf("ValidateInputTypes should not flag the empty type: %+v", details)
	}
	err := ValidateContract(inputSchema(map[string]any{"name": "f", "type": ""}), "inputs")
	if err == nil || !strings.Contains(err.Error(), "type is required") {
		t.Errorf("ValidateContract should reject an empty type on save, got %v", err)
	}
}

// Saving is where an unknown type is caught, with per-field details (docs/22).
func TestCreateRejectsUnknownInputType(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	_, err := svc.Create(ctx, CreateInput{
		SolutionID:  uuid.New(),
		Name:        "Churn",
		Type:        TypeClassification,
		InputSchema: inputSchema(map[string]any{"name": "embedding", "type": "vector"}),
	})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeInvalidInput {
		t.Fatalf("err = %v, want invalid input", err)
	}
	if len(de.Details) != 1 || de.Details[0].Field != "input_schema.inputs[0].type" {
		t.Errorf("details = %+v", de.Details)
	}
}

func TestUpdateRejectsUnknownInputType(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo()
	svc := NewService(repo)
	c, err := svc.Create(ctx, CreateInput{
		SolutionID:  uuid.New(),
		Name:        "Churn",
		Type:        TypeClassification,
		InputSchema: inputSchema(map[string]any{"name": "age", "type": "number"}),
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	bad := inputSchema(map[string]any{"name": "embedding", "type": "vector"})
	if _, err := svc.Update(ctx, c.ID, UpdateInput{InputSchema: &bad}); domerr.As(err) == nil {
		t.Fatalf("Update accepted an unknown type: %v", err)
	}

	// A temporal type is accepted on both paths.
	good := inputSchema(map[string]any{"name": "signup_date", "type": "date"})
	if _, err := svc.Update(ctx, c.ID, UpdateInput{InputSchema: &good}); err != nil {
		t.Fatalf("Update rejected a temporal type: %v", err)
	}
}

// The field-level details must survive to the wire as the docs/22 envelope,
// not just exist on the domain error.
func TestHTTPCreateUnknownInputType422WithDetails(t *testing.T) {
	h := newTestRouter(NewService(newFakeRepo()))
	rec := do(t, h, http.MethodPost, "/api/v1/ai-solutions/"+uuid.New().String()+"/capabilities", map[string]any{
		"name": "Churn",
		"type": "classification",
		"input_schema": map[string]any{"inputs": []any{
			map[string]any{"name": "embedding", "type": "vector"},
		}},
	})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Details []struct {
				Field string `json:"field"`
				Issue string `json:"issue"`
			} `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Error.Code != "VALIDATION_FAILED" {
		t.Errorf("code = %q", body.Error.Code)
	}
	if len(body.Error.Details) != 1 || body.Error.Details[0].Field != "input_schema.inputs[0].type" {
		t.Fatalf("details = %+v", body.Error.Details)
	}
	if !strings.Contains(body.Error.Details[0].Issue, "vector") {
		t.Errorf("issue = %q", body.Error.Details[0].Issue)
	}
}
