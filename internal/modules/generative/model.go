package generative

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// GenerationConfig is the per-version sampling configuration. It is part of the
// prompt version: changing it produces a new version, exactly like changing the
// template.
type GenerationConfig struct {
	// Temperature is optional; nil defers to the provider default.
	Temperature *float64 `json:"temperature,omitempty"`
	// MaxTokens caps generated length. Zero defers to a per-provider default.
	MaxTokens int `json:"max_tokens,omitempty"`
	// Stop are stop sequences that end generation.
	Stop []string `json:"stop,omitempty"`
}

// Validate bounds the sampling config so a bad value is refused at save, not at
// request time.
func (c GenerationConfig) Validate() error {
	if c.Temperature != nil && (*c.Temperature < 0 || *c.Temperature > 2) {
		return fmt.Errorf("temperature must be between 0 and 2")
	}
	if c.MaxTokens < 0 || c.MaxTokens > 32000 {
		return fmt.Errorf("max_tokens must be between 0 and 32000")
	}
	return nil
}

// PromptVersion is one immutable version of a generative capability's prompt.
// Any change to template, system prompt, or generation config is a new version.
type PromptVersion struct {
	ID               uuid.UUID        `json:"id"`
	CapabilityID     uuid.UUID        `json:"capability_id"`
	Version          int              `json:"version"`
	Template         string           `json:"template"`
	SystemPrompt     string           `json:"system_prompt,omitempty"`
	GenerationConfig GenerationConfig `json:"generation_config"`
	Active           bool             `json:"active"`
	CreatedAt        time.Time        `json:"created_at"`
	UpdatedAt        time.Time        `json:"updated_at"`
	CreatedBy        *uuid.UUID       `json:"created_by,omitempty"`
}

// CreateInput is the validated input for adding a new prompt version.
type CreateInput struct {
	CapabilityID     uuid.UUID
	Template         string
	SystemPrompt     string
	GenerationConfig GenerationConfig
	// Activate makes the new version the serving one immediately.
	Activate  bool
	CreatedBy *uuid.UUID
}

// placeholderRe matches {{ field_name }} — the only templating construct. A
// placeholder is a data hole bound to a declared input field, never arbitrary
// code: the whitelist grammar mirrors the feature-transform evaluator's
// posture (user input reaches a live serving path, so no eval, ever).
var placeholderRe = regexp.MustCompile(`{{\s*([a-zA-Z0-9_]+)\s*}}`)

// Placeholders returns the distinct field names referenced by a template, in
// first-seen order.
func Placeholders(template string) []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range placeholderRe.FindAllStringSubmatch(template, -1) {
		name := m[1]
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}

// ValidateTemplate checks a template against the capability's declared input
// fields: every {{placeholder}} must name a declared input. This runs at save
// (P-089 posture: reject bad configuration at the door, never at request time),
// so a prompt referencing a field the contract does not carry can never deploy.
func ValidateTemplate(template string, inputSchema map[string]any) []domerr.Detail {
	if strings.TrimSpace(template) == "" {
		return []domerr.Detail{{Field: "template", Issue: "template is required"}}
	}
	declared := map[string]bool{}
	for _, f := range ai_capability.InputFields(inputSchema) {
		declared[f.Name] = true
	}
	var details []domerr.Detail
	for _, name := range Placeholders(template) {
		if !declared[name] {
			details = append(details, domerr.Detail{
				Field: "template",
				Issue: fmt.Sprintf("placeholder {{%s}} does not match any declared input field", name),
			})
		}
	}
	return details
}

// ListParams paginates a capability's prompt versions.
type ListParams struct {
	CapabilityID uuid.UUID
	Page         int
	PageSize     int
}

// Normalize applies defaults and clamps bounds.
func (p *ListParams) Normalize() {
	if p.Page < 1 {
		p.Page = 1
	}
	if p.PageSize < 1 {
		p.PageSize = 20
	}
	if p.PageSize > 100 {
		p.PageSize = 100
	}
}

// Offset returns the SQL offset for the normalized page.
func (p ListParams) Offset() int { return (p.Page - 1) * p.PageSize }
