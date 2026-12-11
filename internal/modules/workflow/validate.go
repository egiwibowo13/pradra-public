package workflow

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
)

// validate checks a definition against the same philosophy as the P-089
// deployment cross-check: fail loudly at save time, never silently row-by-row
// at run time. It returns a list of issues (empty means valid); a nil error
// means the checks ran, even when they found problems.
//
// A capability whose contract later changes is not re-validated here — the
// workflow version is immutable — but a run pins the version it started with,
// and a version flagged invalid refuses to start new runs, so a broken graph
// stops at the door rather than failing mid-run.
func (s *Service) validate(ctx context.Context, def Definition, workspaceID uuid.UUID) []ValidationIssue {
	var issues []ValidationIssue
	add := func(step, field, issue string) {
		issues = append(issues, ValidationIssue{Step: step, Field: field, Issue: issue})
	}

	if len(def.Steps) == 0 {
		add("", "steps", "a workflow needs at least one step")
		return issues
	}
	if def.Start == "" {
		add("", "start", "start step key is required")
	}

	// Unique keys, valid types, type-specific required fields.
	seen := map[string]bool{}
	for _, st := range def.Steps {
		if st.Key == "" {
			add("", "key", "every step needs a key")
			continue
		}
		if seen[st.Key] {
			add(st.Key, "key", "duplicate step key")
		}
		seen[st.Key] = true
		if !st.Type.valid() {
			add(st.Key, "type", fmt.Sprintf("unknown step type %q", st.Type))
		}
		s.validateStepShape(st, add)
	}
	if def.Start != "" && !seen[def.Start] {
		add(def.Start, "start", "start references a step that is not defined")
	}
	// Give up on graph/ref checks if the shape is already broken: a cycle walk
	// over undefined keys would just produce noise.
	if len(issues) > 0 {
		return issues
	}

	// Cycle detection + a forward order so references can be checked against
	// what is guaranteed to have run earlier.
	order, err := def.toposort()
	if err != nil {
		add("", "steps", err.Error())
		return issues
	}
	position := map[string]int{}
	for i, k := range order {
		position[k] = i
	}

	// Trigger payload fields available to $trigger references.
	triggerFields := map[string]string{} // name -> type
	for _, f := range def.TriggerInputs {
		triggerFields[f.Name] = f.Type
	}
	declaredTrigger := len(def.TriggerInputs) > 0

	for _, st := range def.Steps {
		pos := position[st.Key]

		checkRef := func(field, ref string) (srcType string) {
			if !isRef(ref) {
				return "" // literal
			}
			if f, ok := parseTriggerRef(ref); ok {
				if declaredTrigger {
					t, exists := triggerFields[f]
					if !exists {
						add(st.Key, field, fmt.Sprintf("references trigger field %q which the trigger payload does not declare", f))
						return ""
					}
					return t
				}
				return "" // undeclared payload: cannot type-check, allowed
			}
			if k, out, ok := parseStepRef(ref); ok {
				srcPos, exists := position[k]
				if !exists {
					add(st.Key, field, fmt.Sprintf("references step %q which is not defined", k))
					return ""
				}
				if srcPos >= pos {
					add(st.Key, field, fmt.Sprintf("references step %q which does not always run before %q", k, st.Key))
					return ""
				}
				return s.outputFieldType(ctx, def, k, out)
			}
			add(st.Key, field, fmt.Sprintf("%q is not a valid reference (use $trigger.field or $steps.key.field)", ref))
			return ""
		}

		switch st.Type {
		case StepCapability:
			s.validateCapabilityStep(ctx, st, checkRef, add)
		case StepExternalAction:
			s.validateExternalStep(ctx, st, workspaceID, checkRef, add)
		case StepTransform:
			for out, ref := range st.Mapping {
				checkRef("mapping."+out, ref)
			}
		case StepCondition:
			s.validateCondition(st.Condition, "condition", checkRef, add, st.Key)
		case StepApproval:
			if st.Guard != nil {
				s.validateCondition(st.Guard, "guard", checkRef, add, st.Key)
			}
		}
	}
	return issues
}

// validateStepShape checks the fields a step type requires are present.
func (s *Service) validateStepShape(st Step, add func(step, field, issue string)) {
	switch st.Type {
	case StepCapability:
		if st.CapabilityID == nil {
			add(st.Key, "capability_id", "a capability step needs a capability_id")
		}
	case StepExternalAction:
		if st.ConnectorID == nil {
			add(st.Key, "connector_id", "an external action step needs a connector_id")
		}
	case StepCondition:
		if st.Condition == nil {
			add(st.Key, "condition", "a condition step needs a condition")
		}
		if st.OnTrue == "" && st.OnFalse == "" {
			add(st.Key, "on_true", "a condition step needs at least one of on_true / on_false")
		}
	case StepApproval:
		if st.TTLSeconds <= 0 {
			add(st.Key, "ttl_seconds", "an approval step needs a positive ttl_seconds so a parked run cannot hang forever")
		}
	}
}

// validateCapabilityStep checks the capability exists and every required input
// field of its contract has a mapping whose source type is compatible.
func (s *Service) validateCapabilityStep(ctx context.Context, st Step, checkRef func(field, ref string) string, add func(step, field, issue string)) {
	if st.CapabilityID == nil {
		return
	}
	cap, err := s.caps.Get(ctx, *st.CapabilityID)
	if err != nil {
		add(st.Key, "capability_id", "capability not found or not readable")
		return
	}
	fields := ai_capability.InputFields(cap.InputSchema)
	declared := map[string]ai_capability.FieldType{}
	for _, f := range fields {
		declared[f.Name] = f.Type
		if f.Required {
			if _, mapped := st.Inputs[f.Name]; !mapped {
				add(st.Key, "inputs."+f.Name, fmt.Sprintf("required contract input %q is not mapped", f.Name))
			}
		}
	}
	for dest, ref := range st.Inputs {
		srcType := checkRef("inputs."+dest, ref)
		destType, known := declared[dest]
		if !known {
			add(st.Key, "inputs."+dest, fmt.Sprintf("%q is not an input of this capability's contract", dest))
			continue
		}
		if srcType != "" && !typesCompatible(srcType, string(destType)) {
			add(st.Key, "inputs."+dest, fmt.Sprintf("source type %q is not compatible with contract type %q", srcType, destType))
		}
	}
}

// validateExternalStep checks the connector exists in the workflow's workspace.
func (s *Service) validateExternalStep(ctx context.Context, st Step, workspaceID uuid.UUID, checkRef func(field, ref string) string, add func(step, field, issue string)) {
	for dest, ref := range st.Inputs {
		checkRef("inputs."+dest, ref)
	}
	if st.ConnectorID == nil {
		return
	}
	if s.connectors == nil {
		return // connectors not wired in this deployment; run-time will reject
	}
	ok, err := s.connectors.Exists(ctx, *st.ConnectorID, workspaceID)
	if err != nil {
		add(st.Key, "connector_id", "connector could not be validated")
		return
	}
	if !ok {
		add(st.Key, "connector_id", "connector not found in this workspace")
	}
}

func (s *Service) validateCondition(c *Condition, field string, checkRef func(field, ref string) string, add func(step, field, issue string), stepKey string) {
	if c == nil {
		return
	}
	if !c.Op.valid() {
		add(stepKey, field+".op", fmt.Sprintf("unknown operator %q", c.Op))
	}
	if c.Left == "" {
		add(stepKey, field+".left", "left operand is required")
		return
	}
	checkRef(field+".left", c.Left)
}

// outputFieldType returns the declared type of a field produced by step k, when
// it can be known. A capability step's outputs come from its contract; other
// step types produce loosely-typed maps, so their fields are treated as unknown
// (which makes downstream type checks skip rather than guess).
func (s *Service) outputFieldType(ctx context.Context, def Definition, k, field string) string {
	st, ok := def.step(k)
	if !ok || st.Type != StepCapability || st.CapabilityID == nil {
		return ""
	}
	cap, err := s.caps.Get(ctx, *st.CapabilityID)
	if err != nil {
		return ""
	}
	for _, f := range ai_capability.InputFields(map[string]any{"inputs": cap.OutputSchema["outputs"]}) {
		if f.Name == field {
			return string(f.Type)
		}
	}
	return ""
}

// typesCompatible reports whether a source value of type a can feed a contract
// field of type b. Comparison is by class (numeric / bool / temporal / text),
// mirroring how the prediction validator coerces: a number feeds any numeric
// field, text feeds text/category, and an unknown type is permissive.
func typesCompatible(a, b string) bool {
	ca, cb := fieldClass(a), fieldClass(b)
	if ca == classUnknown || cb == classUnknown {
		return true
	}
	return ca == cb
}

type fclass int

const (
	classUnknown fclass = iota
	classNumeric
	classBool
	classTemporal
	classText
)

func fieldClass(t string) fclass {
	switch ai_capability.FieldType(t) {
	case ai_capability.FieldNumber, ai_capability.FieldFloat, ai_capability.FieldDouble,
		ai_capability.FieldDecimal, ai_capability.FieldInteger, ai_capability.FieldInt:
		return classNumeric
	case ai_capability.FieldBoolean, ai_capability.FieldBool:
		return classBool
	case ai_capability.FieldDate, ai_capability.FieldDatetime, ai_capability.FieldTimestamp:
		return classTemporal
	case ai_capability.FieldString, ai_capability.FieldText, ai_capability.FieldCategory:
		return classText
	default:
		return classUnknown
	}
}
