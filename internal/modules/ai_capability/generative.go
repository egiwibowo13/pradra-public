package ai_capability

import (
	"context"
	"strings"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// SolutionResolver resolves the solution a generative capability is attached to
// when created via AI Studio (P-147): the per-workspace system solution by
// default (lazily provisioned), or a caller-chosen solution as an advanced
// override. Implemented in main by a thin wrapper over *ai_solution.Service.
type SolutionResolver interface {
	EnsureDefaultGenerative(ctx context.Context, workspaceID uuid.UUID) (uuid.UUID, error)
	SolutionInWorkspace(ctx context.Context, solutionID, workspaceID uuid.UUID) (bool, error)
}

// SetSolutionResolver wires the AI Studio solution resolver.
func (s *Service) SetSolutionResolver(r SolutionResolver) { s.solutions = r }

// CreateGenerativeInput is the AI Studio one-shot create: a generative
// capability without the caller having to pick a solution. The solution is
// resolved from the workspace (system solution) unless SolutionID overrides it.
type CreateGenerativeInput struct {
	WorkspaceID  uuid.UUID
	Name         string
	Type         Type
	Description  string
	InputFields  []string
	OutputFields []string
	// SolutionID is the optional "advanced" override; nil auto-attaches to the
	// workspace's AI Studio system solution.
	SolutionID *uuid.UUID
}

// CreateGenerative provisions a generative capability from a flat, LLM-first
// input. It resolves the target solution (system solution by default), builds a
// sensible default contract from the supplied field names, and delegates to
// Create — so the same validation and storage path runs as a classic capability.
func (s *Service) CreateGenerative(ctx context.Context, in CreateGenerativeInput) (*Capability, error) {
	in.Name = strings.TrimSpace(in.Name)
	if err := ValidateName(in.Name); err != nil {
		return nil, domerr.New(domerr.CodeInvalidInput, err.Error())
	}
	if in.WorkspaceID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "workspace_id is required")
	}
	if !in.Type.IsGenerative() {
		return nil, domerr.New(domerr.CodeInvalidInput, "type must be a generative capability type")
	}
	if s.solutions == nil {
		return nil, domerr.New(domerr.CodeInternal, "solution resolver not configured")
	}

	// Resolve the target solution.
	var solutionID uuid.UUID
	if in.SolutionID != nil {
		ok, err := s.solutions.SolutionInWorkspace(ctx, *in.SolutionID, in.WorkspaceID)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, domerr.NewWithDetails(domerr.CodeInvalidInput,
				"invalid solution override",
				domerr.Detail{Field: "solution_id", Issue: "solution does not exist in this workspace"})
		}
		solutionID = *in.SolutionID
	} else {
		id, err := s.solutions.EnsureDefaultGenerative(ctx, in.WorkspaceID)
		if err != nil {
			return nil, err
		}
		solutionID = id
	}

	return s.Create(ctx, CreateInput{
		SolutionID:   solutionID,
		Name:         in.Name,
		Description:  in.Description,
		Type:         in.Type,
		InputSchema:  buildInputSchema(in.InputFields),
		OutputSchema: buildOutputSchema(in.Type, in.OutputFields),
	})
}

// ListGenerativeByWorkspace lists generative capabilities across a workspace (AI
// Studio flat view).
func (s *Service) ListGenerativeByWorkspace(ctx context.Context, workspaceID uuid.UUID, page, pageSize int) ([]*Capability, int, error) {
	if workspaceID == (uuid.UUID{}) {
		return nil, 0, domerr.New(domerr.CodeInvalidInput, "workspace_id is required")
	}
	return s.repo.ListGenerativeByWorkspace(ctx, workspaceID, page, pageSize)
}

// buildInputSchema turns a list of field names into the contract's input schema.
// Every field is text (the only sensible default for prompt placeholders); an
// author can refine types later on the capability. An empty list defaults to a
// single `input` field so a prompt always has something to reference.
func buildInputSchema(fields []string) map[string]any {
	names := cleanFields(fields)
	if len(names) == 0 {
		names = []string{"input"}
	}
	return map[string]any{"inputs": fieldObjects(names)}
}

// buildOutputSchema builds the output contract. Extraction outputs the declared
// fields (defaulting to `result` if none given); embedding outputs a vector under
// `embedding`; generation/summarization output a single `output` text.
func buildOutputSchema(t Type, fields []string) map[string]any {
	switch t {
	case TypeExtraction:
		names := cleanFields(fields)
		if len(names) == 0 {
			names = []string{"result"}
		}
		return map[string]any{"outputs": fieldObjects(names)}
	case TypeEmbedding:
		return map[string]any{"outputs": fieldObjects([]string{"embedding"})}
	default:
		return map[string]any{"outputs": fieldObjects([]string{"output"})}
	}
}

func fieldObjects(names []string) []any {
	out := make([]any, 0, len(names))
	for _, n := range names {
		out = append(out, map[string]any{"name": n, "type": "text"})
	}
	return out
}

// cleanFields trims, drops blanks, and de-duplicates field names in order.
func cleanFields(fields []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, f := range fields {
		n := strings.TrimSpace(f)
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
	}
	return out
}
