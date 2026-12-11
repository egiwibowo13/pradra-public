package workflow

import (
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// StepType is the closed set of step kinds. It is deliberately closed: a
// workflow must not become a shadow app platform running arbitrary code
// (docs/future/02 "Risks"). Custom logic belongs in an isolated plugin, not
// here.
type StepType string

const (
	// StepCapability calls a deployed capability's prediction endpoint.
	StepCapability StepType = "capability"
	// StepCondition branches on a comparison over prior outputs.
	StepCondition StepType = "condition"
	// StepExternalAction calls a registered connector (e.g. create a work order).
	StepExternalAction StepType = "external_action"
	// StepApproval pauses the run until an authorized user approves or rejects.
	StepApproval StepType = "approval"
	// StepTransform reshapes fields between steps via a declarative mapping —
	// never a script.
	StepTransform StepType = "transform"
)

func (t StepType) valid() bool {
	switch t {
	case StepCapability, StepCondition, StepExternalAction, StepApproval, StepTransform:
		return true
	}
	return false
}

// Operator is the comparison a condition (or an approval guard) applies.
type Operator string

const (
	OpEQ  Operator = "=="
	OpNE  Operator = "!="
	OpGT  Operator = ">"
	OpGTE Operator = ">="
	OpLT  Operator = "<"
	OpLTE Operator = "<="
)

func (o Operator) valid() bool {
	switch o {
	case OpEQ, OpNE, OpGT, OpGTE, OpLT, OpLTE:
		return true
	}
	return false
}

// Condition is a single comparison between a referenced value and a literal.
// It is not an expression language: one left reference, one operator, one right
// literal. That is enough to branch a workflow and keeps the closed-set promise
// (no eval, no user functions) that the P-088 feature evaluator also holds.
type Condition struct {
	Left  string   `json:"left"` // a reference (see resolveRef)
	Op    Operator `json:"op"`
	Right any      `json:"right"` // a JSON literal
}

// Step is one node of the DAG. Fields are type-specific; validation checks that
// the ones a given Type needs are present and the rest are absent-or-ignored.
type Step struct {
	Key  string   `json:"key"`
	Type StepType `json:"type"`

	// Next is the default successor step key, "" for a terminal step. A condition
	// uses OnTrue/OnFalse instead.
	Next string `json:"next,omitempty"`

	// Capability / external_action / transform: field mappings. Each value is a
	// reference or a literal (a value not starting with "$").
	CapabilityID *uuid.UUID        `json:"capability_id,omitempty"`
	ConnectorID  *uuid.UUID        `json:"connector_id,omitempty"`
	Idempotent   bool              `json:"idempotent,omitempty"`
	Inputs       map[string]string `json:"inputs,omitempty"`
	Mapping      map[string]string `json:"mapping,omitempty"`

	// Condition.
	Condition *Condition `json:"condition,omitempty"`
	OnTrue    string     `json:"on_true,omitempty"`
	OnFalse   string     `json:"on_false,omitempty"`

	// Approval.
	TTLSeconds int64      `json:"ttl_seconds,omitempty"`
	Guard      *Condition `json:"guard,omitempty"`
}

// successors returns the step keys this step can hand control to.
func (s Step) successors() []string {
	if s.Type == StepCondition {
		var out []string
		if s.OnTrue != "" {
			out = append(out, s.OnTrue)
		}
		if s.OnFalse != "" {
			out = append(out, s.OnFalse)
		}
		return out
	}
	if s.Next != "" {
		return []string{s.Next}
	}
	return nil
}

// TriggerKind declares how a workflow may be started, mirrored into the runtime
// Trigger recorded on each run.
type TriggerKind string

const (
	TriggerAPI      TriggerKind = "api"
	TriggerSchedule TriggerKind = "schedule"
	TriggerEvent    TriggerKind = "event"
)

// TriggerDef declares one enabled trigger. An event trigger names the platform
// event that starts a run (e.g. "batch_prediction.succeeded", "drift.succeeded").
type TriggerDef struct {
	Kind  TriggerKind `json:"kind"`
	Event string      `json:"event,omitempty"`
}

// Definition is the DAG plus its declared triggers and trigger-payload schema.
// The trigger schema lets save-time validation check that a capability step's
// inputs mapped from the trigger payload actually exist and have compatible
// types, the same way it checks references to prior step outputs.
type Definition struct {
	// Start is the entry step key.
	Start string `json:"start"`
	Steps []Step `json:"steps"`

	// TriggerInputs declares the fields a trigger payload carries, so mappings
	// from "$trigger.x" can be type-checked at save.
	TriggerInputs []FieldDecl  `json:"trigger_inputs,omitempty"`
	Triggers      []TriggerDef `json:"triggers,omitempty"`
}

// FieldDecl is a declared field of the trigger payload. Type is a P-089 field
// type name; an empty type is untyped (checked only for presence).
type FieldDecl struct {
	Name     string `json:"name"`
	Type     string `json:"type,omitempty"`
	Required bool   `json:"required,omitempty"`
}

// step returns the step with the given key, or ok=false.
func (d Definition) step(key string) (Step, bool) {
	for _, s := range d.Steps {
		if s.Key == key {
			return s, true
		}
	}
	return Step{}, false
}

// eventTriggers returns the event names this definition subscribes to.
func (d Definition) eventTriggers() []string {
	var out []string
	for _, t := range d.Triggers {
		if t.Kind == TriggerEvent && t.Event != "" {
			out = append(out, t.Event)
		}
	}
	return out
}

// refKind classifies a mapping value. A value starting with "$" is a reference
// into the run context; anything else is a literal constant.
const (
	refPrefixTrigger = "$trigger."
	refPrefixSteps   = "$steps."
)

// isRef reports whether v is a reference rather than a literal.
func isRef(v string) bool { return strings.HasPrefix(v, "$") }

// parseStepRef splits "$steps.<key>.<field>" into its step key and field.
func parseStepRef(v string) (stepKey, field string, ok bool) {
	if !strings.HasPrefix(v, refPrefixSteps) {
		return "", "", false
	}
	rest := strings.TrimPrefix(v, refPrefixSteps)
	i := strings.IndexByte(rest, '.')
	if i <= 0 || i == len(rest)-1 {
		return "", "", false
	}
	return rest[:i], rest[i+1:], true
}

// parseTriggerRef splits "$trigger.<field>" into its field name.
func parseTriggerRef(v string) (field string, ok bool) {
	if !strings.HasPrefix(v, refPrefixTrigger) {
		return "", false
	}
	f := strings.TrimPrefix(v, refPrefixTrigger)
	if f == "" {
		return "", false
	}
	return f, true
}

// toposort returns the step keys in an order where every edge points forward,
// or an error naming a cycle. The graph is the successor edges of every step
// reachable from Start. A workflow is a DAG; a cycle (including a workflow that
// could re-enter itself) is refused at save so it can never spin at run time.
func (d Definition) toposort() ([]string, error) {
	const (
		white = 0 // unvisited
		gray  = 1 // on the current DFS stack
		black = 2 // fully explored
	)
	color := map[string]int{}
	var order []string
	var visit func(key string) error
	visit = func(key string) error {
		color[key] = gray
		s, ok := d.step(key)
		if !ok {
			return fmt.Errorf("step %q referenced but not defined", key)
		}
		for _, next := range s.successors() {
			switch color[next] {
			case gray:
				return fmt.Errorf("cycle detected through step %q", next)
			case white:
				if err := visit(next); err != nil {
					return err
				}
			}
		}
		color[key] = black
		// Prepend: a node is finished after its successors, so prepending yields
		// a forward (predecessor-first) order.
		order = append([]string{key}, order...)
		return nil
	}
	if err := visit(d.Start); err != nil {
		return nil, err
	}
	return order, nil
}
