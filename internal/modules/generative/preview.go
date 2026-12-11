package generative

import (
	"context"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	"github.com/aiforge/aiforge/internal/modules/modeladapter"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// PreviewUsage is the metered token spend of a single preview call.
type PreviewUsage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

// PreviewResult is the outcome of testing a prompt version against sample inputs
// (P-146 playground). It is a DRAFT call: it renders the given version's template
// and calls the pinned model, but nothing is written to prediction history, no
// budget is charged against the serving budget, and the content filter is not
// applied — the author wants to see the raw model output while iterating. The
// version does not need to be active, so an unactivated draft can be tested.
type PreviewResult struct {
	PromptVersion   int            `json:"prompt_version"`
	RenderedPrompt  string         `json:"rendered_prompt"`
	Output          map[string]any `json:"output"`
	ModelIdentifier string         `json:"model_identifier"`
	Usage           PreviewUsage   `json:"usage"`
	// Draft is always true — a marker for the UI that this was not a production
	// prediction (not logged, not budgeted).
	Draft bool `json:"draft"`
}

// SetModelResolver wires the pinned-adapter resolver used by the preview path.
func (s *Service) SetModelResolver(m ModelResolver) { s.models = m }

// Preview renders a prompt version with the supplied inputs and calls the pinned
// model, returning the rendered prompt and the shaped output WITHOUT touching the
// serving path (no history, no budget, no content filter). Used by the authoring
// playground to test any version — active or draft — before it is deployed.
//
// version == 0 previews the active version. Inputs fill template placeholders;
// unlike the serving path they are NOT contract-validated here (a draft may be
// partial), they are only substituted into holes — user data can never become
// template syntax (same injection separation as render).
func (s *Service) Preview(ctx context.Context, capabilityID uuid.UUID, version int, inputs map[string]any) (*PreviewResult, error) {
	cap, err := s.generativeCapability(ctx, capabilityID)
	if err != nil {
		return nil, err
	}
	if s.models == nil {
		return nil, domerr.New(domerr.CodeInternal, "model resolver not configured")
	}

	var pv *PromptVersion
	if version == 0 {
		pv, err = s.repo.GetActive(ctx, capabilityID)
	} else {
		pv, err = s.repo.GetVersion(ctx, capabilityID, version)
	}
	if err != nil {
		return nil, err
	}

	adapter, modelID, err := s.models.ResolveForCapability(ctx, capabilityID, 0)
	if err != nil {
		return nil, err
	}

	rendered := render(pv.Template, inputs)
	outputField := ai_capability.PrimaryOutputField(cap.OutputSchema)

	switch {
	case cap.Type.IsEmbedding():
		res, err := adapter.Embed(ctx, modeladapter.EmbedRequest{ModelIdentifier: modelID, Inputs: []string{rendered}})
		if err != nil {
			return nil, err
		}
		if len(res.Vectors) != 1 {
			return nil, domerr.New(domerr.CodeInternal, "embedding model returned no vector")
		}
		return &PreviewResult{
			PromptVersion:   pv.Version,
			RenderedPrompt:  rendered,
			Output:          map[string]any{outputField: res.Vectors[0]},
			ModelIdentifier: res.ModelIdentifier,
			Usage:           PreviewUsage{InputTokens: res.Usage.InputTokens, OutputTokens: res.Usage.OutputTokens},
			Draft:           true,
		}, nil

	case cap.Type.IsExtraction():
		res, err := adapter.Generate(ctx, modeladapter.GenerateRequest{
			ModelIdentifier: modelID, System: pv.SystemPrompt, Prompt: rendered,
			Config: modeladapter.GenerationConfig{Temperature: pv.GenerationConfig.Temperature, MaxTokens: pv.GenerationConfig.MaxTokens, Stop: pv.GenerationConfig.Stop},
		})
		if err != nil {
			return nil, err
		}
		outcome := validateExtraction(res.Text, cap.OutputSchema)
		if outcome.Unparseable {
			// Draft testing surfaces the raw text so the author can see WHY the
			// model did not return structured output, rather than a 500.
			return &PreviewResult{
				PromptVersion:   pv.Version,
				RenderedPrompt:  rendered,
				Output:          map[string]any{outputField: res.Text, "_unparseable": true},
				ModelIdentifier: res.ModelIdentifier,
				Usage:           PreviewUsage{InputTokens: res.Usage.InputTokens, OutputTokens: res.Usage.OutputTokens},
				Draft:           true,
			}, nil
		}
		return &PreviewResult{
			PromptVersion:   pv.Version,
			RenderedPrompt:  rendered,
			Output:          outcome.Fields,
			ModelIdentifier: res.ModelIdentifier,
			Usage:           PreviewUsage{InputTokens: res.Usage.InputTokens, OutputTokens: res.Usage.OutputTokens},
			Draft:           true,
		}, nil

	default: // text_generation, summarization
		res, err := adapter.Generate(ctx, modeladapter.GenerateRequest{
			ModelIdentifier: modelID, System: pv.SystemPrompt, Prompt: rendered,
			Config: modeladapter.GenerationConfig{Temperature: pv.GenerationConfig.Temperature, MaxTokens: pv.GenerationConfig.MaxTokens, Stop: pv.GenerationConfig.Stop},
		})
		if err != nil {
			return nil, err
		}
		return &PreviewResult{
			PromptVersion:   pv.Version,
			RenderedPrompt:  rendered,
			Output:          map[string]any{outputField: res.Text},
			ModelIdentifier: res.ModelIdentifier,
			Usage:           PreviewUsage{InputTokens: res.Usage.InputTokens, OutputTokens: res.Usage.OutputTokens},
			Draft:           true,
		}, nil
	}
}
