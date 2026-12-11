package ai_capability

import (
	"fmt"
	"math"
	"strings"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
	"github.com/aiforge/aiforge/internal/pkg/temporal"
)

// FieldType is a declared type of an input contract field (P-089). The
// capability owns its contract, so the vocabulary lives here; the prediction
// module validates requests against it and the deployment module reads the
// declared fields to cross-check a feature set's derived features.
type FieldType string

const (
	// FieldUntyped accepts any value. ValidateContract has required a non-empty
	// type since P-021, so a saved contract cannot introduce one; it exists so
	// the request-time validator stays lenient toward any row that predates
	// that check or was written straight to the database.
	FieldUntyped FieldType = ""

	FieldString   FieldType = "string"
	FieldText     FieldType = "text"
	FieldCategory FieldType = "category"

	FieldNumber  FieldType = "number"
	FieldFloat   FieldType = "float"
	FieldDouble  FieldType = "double"
	FieldDecimal FieldType = "decimal"

	FieldInteger FieldType = "integer"
	FieldInt     FieldType = "int"

	FieldBoolean FieldType = "boolean"
	FieldBool    FieldType = "bool"

	// Temporal types. Values must parse as one of internal/pkg/temporal.Layouts
	// and are canonicalized to RFC3339 UTC before reaching the runtime.
	FieldDate      FieldType = "date"
	FieldDatetime  FieldType = "datetime"
	FieldTimestamp FieldType = "timestamp"
)

// Valid reports whether t is a known contract field type. The empty type is
// valid here (see FieldUntyped); ValidateContract rejects it separately at
// save time.
func (t FieldType) Valid() bool {
	switch t {
	case FieldUntyped,
		FieldString, FieldText, FieldCategory,
		FieldNumber, FieldFloat, FieldDouble, FieldDecimal,
		FieldInteger, FieldInt,
		FieldBoolean, FieldBool,
		FieldDate, FieldDatetime, FieldTimestamp:
		return true
	}
	return false
}

// IsTemporal reports whether t denotes an instant.
func (t FieldType) IsTemporal() bool {
	switch t {
	case FieldDate, FieldDatetime, FieldTimestamp:
		return true
	}
	return false
}

// knownFieldTypes lists the named types for error messages, in a stable order.
var knownFieldTypes = []FieldType{
	FieldString, FieldText, FieldCategory,
	FieldNumber, FieldFloat, FieldDouble, FieldDecimal,
	FieldInteger, FieldInt,
	FieldBoolean, FieldBool,
	FieldDate, FieldDatetime, FieldTimestamp,
}

func fieldTypeList() string {
	parts := make([]string, 0, len(knownFieldTypes))
	for _, t := range knownFieldTypes {
		parts = append(parts, string(t))
	}
	return strings.Join(parts, ", ")
}

// ContractField is one declared field of an input contract.
type ContractField struct {
	Name     string
	Type     FieldType
	Required bool
}

// InputFields extracts the declared input fields from an input schema of the
// shape {"inputs": [{"name","type","required"?}, ...]}. Fields are required by
// default unless "required" is explicitly false, since a prediction cannot run
// without its inputs.
func InputFields(inputSchema map[string]any) []ContractField {
	return schemaFields(inputSchema, "inputs")
}

// OutputFields extracts the declared output fields from an output schema of
// the shape {"outputs": [{"name","type","required"?}, ...]} — the mirror of
// InputFields, used by the agent runtime (P-161) to validate a finalized
// result against the output contract.
func OutputFields(outputSchema map[string]any) []ContractField {
	return schemaFields(outputSchema, "outputs")
}

// schemaFields extracts contract fields from schema[arrayKey]. Fields are
// required by default unless "required" is explicitly false.
func schemaFields(schema map[string]any, arrayKey string) []ContractField {
	raw, ok := schema[arrayKey].([]any)
	if !ok {
		return nil
	}
	var out []ContractField
	for _, f := range raw {
		m, ok := f.(map[string]any)
		if !ok {
			continue
		}
		name, _ := m["name"].(string)
		if strings.TrimSpace(name) == "" {
			continue
		}
		typ, _ := m["type"].(string)
		required := true
		if v, ok := m["required"].(bool); ok {
			required = v
		}
		out = append(out, ContractField{
			Name:     name,
			Type:     FieldType(strings.ToLower(strings.TrimSpace(typ))),
			Required: required,
		})
	}
	return out
}

// CheckValues validates a value map against declared contract fields: required
// fields must be present (and non-nil), and every present value must match its
// declared type. prefix qualifies the field path in details (e.g. "args.",
// "outputs."). It mirrors the type rules of prediction/validate.go but does no
// temporal canonicalization — callers that forward values to the serving path
// get canonicalization there.
//
// Used by the agent tool registry (P-160) to validate tool args BEFORE
// dispatch, and by the agent runtime (P-161) to validate a run's goal input
// and its finalized output. One vocabulary, one checker.
func CheckValues(fields []ContractField, values map[string]any, prefix string) []domerr.Detail {
	var details []domerr.Detail
	for _, f := range fields {
		v, present := values[f.Name]
		if !present || v == nil {
			if f.Required {
				details = append(details, domerr.Detail{Field: prefix + f.Name, Issue: "is required"})
			}
			continue
		}
		if issue := checkValueType(f.Type, v); issue != "" {
			details = append(details, domerr.Detail{Field: prefix + f.Name, Issue: issue})
		}
	}
	return details
}

// checkValueType returns an issue string when v does not match the declared
// contract type, or "" when it matches. JSON numbers decode to float64, so an
// integer is an integral float64. Unknown declared types are accepted here —
// they are rejected when the contract is saved (ValidateInputTypes), never at
// call time, the same request-time leniency prediction/validate.go applies.
func checkValueType(typ FieldType, v any) string {
	switch typ {
	case FieldString, FieldText, FieldCategory:
		if _, ok := v.(string); !ok {
			return "must be a string"
		}
	case FieldNumber, FieldFloat, FieldDouble, FieldDecimal:
		if !isJSONNumber(v) {
			return "must be a number"
		}
	case FieldInteger, FieldInt:
		f, ok := v.(float64)
		if !ok {
			return "must be an integer"
		}
		if f != math.Trunc(f) {
			return "must be an integer"
		}
	case FieldBoolean, FieldBool:
		if _, ok := v.(bool); !ok {
			return "must be a boolean"
		}
	case FieldDate, FieldDatetime, FieldTimestamp:
		s, ok := v.(string)
		if !ok {
			return "must be a datetime string"
		}
		if _, err := temporal.Parse(s); err != nil {
			return "must be a datetime in an accepted layout"
		}
	}
	return ""
}

func isJSONNumber(v any) bool {
	switch v.(type) {
	case float64, int, int64:
		return true
	}
	return false
}

// DefaultOutputField is the key a served prediction is stored under when a
// capability's contract declares no output fields.
const DefaultOutputField = "prediction"

// PrimaryOutputField returns the first declared output field name from an
// output schema of shape {"outputs": [{"name",...}]}, defaulting to
// DefaultOutputField.
//
// This is the key the serving path writes the prediction under, and therefore
// the key prediction history holds it under — drift detection (P-082) reads
// the live prediction distribution back out by this name, so the two must
// agree on one definition rather than each guessing.
func PrimaryOutputField(outputSchema map[string]any) string {
	raw, ok := outputSchema["outputs"].([]any)
	if !ok {
		return DefaultOutputField
	}
	for _, f := range raw {
		m, ok := f.(map[string]any)
		if !ok {
			continue
		}
		if name, ok := m["name"].(string); ok && strings.TrimSpace(name) != "" {
			return name
		}
	}
	return DefaultOutputField
}

// ValidateInputTypes rejects declared input types outside the whitelist,
// returning one detail per offending field.
//
// This runs when a capability is saved, not when a prediction request arrives.
// Rejecting at request time would make every already-deployed capability with
// an unrecognized type start failing the moment this ships; rejecting at save
// time stops bad configuration at the door and lets existing contracts keep
// serving until someone edits them.
func ValidateInputTypes(inputSchema map[string]any) []domerr.Detail {
	var details []domerr.Detail
	for i, f := range InputFields(inputSchema) {
		if f.Type.Valid() {
			continue
		}
		details = append(details, domerr.Detail{
			Field: fmt.Sprintf("input_schema.inputs[%d].type", i),
			Issue: fmt.Sprintf("unknown type %q: allowed types are %s", f.Type, fieldTypeList()),
		})
	}
	return details
}
