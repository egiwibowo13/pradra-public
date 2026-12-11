// Package ai_capability implements the AI Capability module (P-021): a modular,
// contract-bound intelligence unit within an AI Solution. Each capability has a
// type and an input/output contract (JSON) validated on save. Model binding
// arrives in P-022.
//
// See docs/06-ai-capability.md and plans/P-021-ai-capability-crud.md.
package ai_capability

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Type is the kind of intelligence a capability delivers (docs/06).
type Type string

const (
	TypeClassification    Type = "classification"
	TypeRegression        Type = "regression"
	TypeForecasting       Type = "forecasting"
	TypeClustering        Type = "clustering"
	TypeRecommendation    Type = "recommendation"
	TypeAnomalyDetection  Type = "anomaly_detection"
	TypeTimeSeriesAnomaly Type = "time_series_anomaly"

	// Generative capability types (P-141). Backed by an LLM adapter (P-140) +
	// versioned prompt rather than a trained model artifact, but still
	// contract-bound: a REST consumer of POST /predict/{capability} cannot tell
	// a classifier from an LLM, which is the point (Preserve the Contract).
	TypeTextGeneration Type = "text_generation"
	TypeSummarization  Type = "summarization"
	TypeExtraction     Type = "extraction"
	TypeEmbedding      Type = "embedding"

	// TypeAgent (P-161) is a goal-shaped capability: an LLM-backed plan → tool →
	// observe loop that runs until it emits an output validating against the
	// output contract (or a guardrail stops it). Deliberately NOT generative for
	// dispatch purposes: an agent run can park for human approval, so it serves
	// through its own async run API (POST /capabilities/{id}/agent-runs), never
	// through the synchronous POST /predict/{capability} path.
	TypeAgent Type = "agent"
)

// Valid reports whether t is a known capability type.
func (t Type) Valid() bool {
	switch t {
	case TypeClassification, TypeRegression, TypeForecasting, TypeClustering,
		TypeRecommendation, TypeAnomalyDetection, TypeTimeSeriesAnomaly,
		TypeTextGeneration, TypeSummarization, TypeExtraction, TypeEmbedding,
		TypeAgent:
		return true
	}
	return false
}

// IsGenerative reports whether t is an LLM-backed generative type (P-141). The
// serving path dispatches on this: generative capabilities route to the model
// adapter + prompt, classic ones to the ML inference runtime.
func (t Type) IsGenerative() bool {
	switch t {
	case TypeTextGeneration, TypeSummarization, TypeExtraction, TypeEmbedding:
		return true
	}
	return false
}

// IsExtraction reports whether t returns structured fields validated against the
// output contract (a null field on failure, never a guessed value).
func (t Type) IsExtraction() bool { return t == TypeExtraction }

// IsEmbedding reports whether t returns a vector rather than generated text.
func (t Type) IsEmbedding() bool { return t == TypeEmbedding }

// IsAgent reports whether t is the autonomous agent type (P-161). Agent
// capabilities use the same contract machinery and model pin as generative
// ones but run through the agent runtime, never the /predict serving path.
func (t Type) IsAgent() bool { return t == TypeAgent }

// Status is the lifecycle state of a capability (docs/06). P-021 stores it but
// does not implement transition endpoints; transitions arrive with training and
// deployment.
type Status string

const (
	StatusDraft      Status = "draft"
	StatusConfigured Status = "configured"
	StatusTrained    Status = "trained"
	StatusDeployed   Status = "deployed"
	StatusMonitored  Status = "monitored"
	StatusRetired    Status = "retired"
)

// The forward lifecycle (draft→configured→trained→deployed→monitored) is NOT a
// manually-set field: it is derived from real work — a defined contract, a bound
// model, a running deployment, monitoring activity — by Service.EffectiveStatus.
// Only `retired` is a deliberate, stored user decision. See service.go.

// Capability is a contract-bound intelligence unit within a solution.
type Capability struct {
	ID           uuid.UUID      `json:"id"`
	SolutionID   uuid.UUID      `json:"solution_id"`
	Name         string         `json:"name"`
	Description  string         `json:"description"`
	Type         Type           `json:"type"`
	InputSchema  map[string]any `json:"input_schema"`
	OutputSchema map[string]any `json:"output_schema"`
	// AcceptanceCriteria gates publish (P-051): all rules must pass against
	// the model's latest succeeded evaluation report.
	AcceptanceCriteria AcceptanceCriteria `json:"acceptance_criteria"`
	Status             Status             `json:"status"`
	Version            int                `json:"version"`
	CreatedAt          time.Time          `json:"created_at"`
	UpdatedAt          time.Time          `json:"updated_at"`
	UpdatedBy          *uuid.UUID         `json:"updated_by,omitempty"`
	DeletedAt          *time.Time         `json:"deleted_at,omitempty"`
}

// ValidateName returns an error if name is not a valid capability name.
func ValidateName(name string) error {
	n := strings.TrimSpace(name)
	if n == "" {
		return fmt.Errorf("name is required")
	}
	if len(n) > 128 {
		return fmt.Errorf("name must be at most 128 characters")
	}
	return nil
}

// ValidateContract validates an input or output contract schema. A contract is
// a JSON object that may contain an array under "inputs" (input) or "outputs"
// (output); each field must have a string "name" and a string "type". An empty
// object is allowed (the capability is still a draft).
func ValidateContract(schema map[string]any, arrayKey string) error {
	if schema == nil {
		return nil // treated as empty
	}
	if _, err := json.Marshal(schema); err != nil {
		return fmt.Errorf("invalid %s contract: %w", arrayKey, err)
	}
	raw, ok := schema[arrayKey]
	if !ok || raw == nil {
		return nil // no field list yet
	}
	fields, ok := raw.([]any)
	if !ok {
		return fmt.Errorf("%s must be an array", arrayKey)
	}
	for i, f := range fields {
		m, ok := f.(map[string]any)
		if !ok {
			return fmt.Errorf("%s[%d] must be an object", arrayKey, i)
		}
		name, _ := m["name"].(string)
		typ, _ := m["type"].(string)
		if strings.TrimSpace(name) == "" {
			return fmt.Errorf("%s[%d].name is required", arrayKey, i)
		}
		if strings.TrimSpace(typ) == "" {
			return fmt.Errorf("%s[%d].type is required", arrayKey, i)
		}
	}
	return nil
}

// CreateInput is the validated input for creating a capability.
type CreateInput struct {
	SolutionID   uuid.UUID
	Name         string
	Description  string
	Type         Type
	InputSchema  map[string]any
	OutputSchema map[string]any
}

// UpdateInput is the partial-update input. Nil fields are untouched.
type UpdateInput struct {
	Name               *string
	Description        *string
	InputSchema        *map[string]any
	OutputSchema       *map[string]any
	AcceptanceCriteria *AcceptanceCriteria
}

// ListParams controls listing capabilities within a solution.
type ListParams struct {
	SolutionID uuid.UUID
	Page       int
	PageSize   int
}

// Normalize applies defaults and clamps bounds.
func (p *ListParams) Normalize() {
	if p.Page < 1 {
		p.Page = 1
	}
	if p.PageSize < 1 {
		p.PageSize = 50
	}
	if p.PageSize > 200 {
		p.PageSize = 200
	}
}

// Offset returns the SQL offset for the normalized page.
func (p ListParams) Offset() int { return (p.Page - 1) * p.PageSize }
