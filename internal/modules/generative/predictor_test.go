package generative

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	"github.com/aiforge/aiforge/internal/modules/modeladapter"
	"github.com/aiforge/aiforge/internal/modules/prediction"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// fakeAdapter is a canned modeladapter.Adapter.
type fakeAdapter struct {
	genText string
	genErr  error
	vector  []float64
	lastReq modeladapter.GenerateRequest
}

func (f *fakeAdapter) Provider() modeladapter.Provider { return modeladapter.ProviderAnthropic }
func (f *fakeAdapter) Generate(_ context.Context, req modeladapter.GenerateRequest) (modeladapter.GenerateResult, error) {
	f.lastReq = req
	if f.genErr != nil {
		return modeladapter.GenerateResult{}, f.genErr
	}
	return modeladapter.GenerateResult{ModelIdentifier: req.ModelIdentifier, Text: f.genText, Usage: modeladapter.TokenUsage{InputTokens: 1, OutputTokens: 1}}, nil
}
func (f *fakeAdapter) Embed(_ context.Context, req modeladapter.EmbedRequest) (modeladapter.EmbedResult, error) {
	return modeladapter.EmbedResult{ModelIdentifier: req.ModelIdentifier, Vectors: [][]float64{f.vector}}, nil
}

type fakeResolver struct {
	adapter modeladapter.Adapter
	modelID string
}

func (f fakeResolver) ResolveForCapability(context.Context, uuid.UUID, int) (modeladapter.Adapter, string, error) {
	return f.adapter, f.modelID, nil
}

// promptRepoStub serves one active prompt; unused methods are no-ops.
type promptRepoStub struct{ active *PromptVersion }

func (s promptRepoStub) Create(context.Context, CreateInput) (*PromptVersion, error) { return nil, nil }
func (s promptRepoStub) GetVersion(context.Context, uuid.UUID, int) (*PromptVersion, error) {
	return nil, nil
}
func (s promptRepoStub) GetActive(context.Context, uuid.UUID) (*PromptVersion, error) {
	if s.active == nil {
		return nil, domerr.New(domerr.CodeNotFound, "no active prompt")
	}
	return s.active, nil
}
func (s promptRepoStub) List(context.Context, ListParams) ([]*PromptVersion, int, error) {
	return nil, 0, nil
}
func (s promptRepoStub) Activate(context.Context, uuid.UUID, int) (*PromptVersion, error) {
	return nil, nil
}
func (s promptRepoStub) Deactivate(context.Context, uuid.UUID) error { return nil }

func routeFor(t ai_capability.Type, out map[string]any) prediction.Route {
	return prediction.Route{Type: t, OutputSchema: out}
}

func TestPredictTextGeneration(t *testing.T) {
	prompts := promptRepoStub{active: &PromptVersion{Template: "Say hi to {{name}}"}}
	adapter := &fakeAdapter{genText: "Hi Ada!"}
	p := NewPredictor(prompts, fakeResolver{adapter: adapter, modelID: "claude-opus-4-8"})

	capID := uuid.New()
	resp, err := p.Predict(context.Background(), prediction.PredictRequest{
		CapabilityID: capID,
		Inputs:       map[string]any{"name": "Ada"},
		Route:        routeFor(ai_capability.TypeTextGeneration, map[string]any{}),
	})
	if err != nil {
		t.Fatalf("Predict: %v", err)
	}
	// Output shaped under the default field — indistinguishable from a classifier.
	if resp.Outputs["prediction"] != "Hi Ada!" {
		t.Errorf("outputs = %v", resp.Outputs)
	}
	// The pinned exact model reached the request (lineage).
	if adapter.lastReq.ModelIdentifier != "claude-opus-4-8" {
		t.Errorf("model = %q", adapter.lastReq.ModelIdentifier)
	}
	// Rendered prompt carried the input.
	if adapter.lastReq.Prompt != "Say hi to Ada" {
		t.Errorf("prompt = %q", adapter.lastReq.Prompt)
	}
}

func TestPredictExtractionInvalidIsStructuredError(t *testing.T) {
	prompts := promptRepoStub{active: &PromptVersion{Template: "Extract from {{doc}}"}}
	adapter := &fakeAdapter{genText: "sorry, no json here"}
	p := NewPredictor(prompts, fakeResolver{adapter: adapter, modelID: "m"})

	out := map[string]any{"outputs": []any{map[string]any{"name": "total", "type": "number"}}}
	_, err := p.Predict(context.Background(), prediction.PredictRequest{
		CapabilityID: uuid.New(),
		Inputs:       map[string]any{"doc": "x"},
		Route:        routeFor(ai_capability.TypeExtraction, out),
	})
	if err == nil {
		t.Fatal("expected structured error for unparseable extraction, got nil")
	}
}

func TestPredictExtractionShapesFields(t *testing.T) {
	prompts := promptRepoStub{active: &PromptVersion{Template: "Extract from {{doc}}"}}
	adapter := &fakeAdapter{genText: `{"total": 99.0, "vendor": "Acme"}`}
	p := NewPredictor(prompts, fakeResolver{adapter: adapter, modelID: "m"})

	out := map[string]any{"outputs": []any{
		map[string]any{"name": "total", "type": "number"},
		map[string]any{"name": "vendor", "type": "string"},
	}}
	resp, err := p.Predict(context.Background(), prediction.PredictRequest{
		CapabilityID: uuid.New(),
		Inputs:       map[string]any{"doc": "x"},
		Route:        routeFor(ai_capability.TypeExtraction, out),
	})
	if err != nil {
		t.Fatalf("Predict: %v", err)
	}
	if resp.Outputs["total"] != 99.0 || resp.Outputs["vendor"] != "Acme" {
		t.Errorf("outputs = %v", resp.Outputs)
	}
}

func TestPredictEmbedding(t *testing.T) {
	prompts := promptRepoStub{active: &PromptVersion{Template: "{{text}}"}}
	adapter := &fakeAdapter{vector: []float64{0.1, 0.2, 0.3}}
	p := NewPredictor(prompts, fakeResolver{adapter: adapter, modelID: "embed-1"})

	resp, err := p.Predict(context.Background(), prediction.PredictRequest{
		CapabilityID: uuid.New(),
		Inputs:       map[string]any{"text": "hello"},
		Route:        routeFor(ai_capability.TypeEmbedding, map[string]any{}),
	})
	if err != nil {
		t.Fatalf("Predict: %v", err)
	}
	vec, ok := resp.Outputs["prediction"].([]float64)
	if !ok || len(vec) != 3 {
		t.Errorf("embedding output = %v", resp.Outputs)
	}
}
