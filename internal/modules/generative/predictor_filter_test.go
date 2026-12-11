package generative

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	"github.com/aiforge/aiforge/internal/modules/modeladapter"
	"github.com/aiforge/aiforge/internal/modules/prediction"
)

type fakeFilterSource struct{ filter ContentFilter }

func (f fakeFilterSource) ContentFilter(context.Context, uuid.UUID) (ContentFilter, error) {
	return f.filter, nil
}

type fakeSafety struct{ stages []string }

func (s *fakeSafety) FilterHit(_ string, stage string) { s.stages = append(s.stages, stage) }

// countingAdapter records whether Generate was called.
type countingAdapter struct {
	fakeAdapter
	calls int
}

func (a *countingAdapter) Generate(ctx context.Context, req modeladapter.GenerateRequest) (modeladapter.GenerateResult, error) {
	a.calls++
	return a.fakeAdapter.Generate(ctx, req)
}

func TestServingFilterWithholdsOutput(t *testing.T) {
	prompts := promptRepoStub{active: &PromptVersion{Template: "Say {{x}}"}}
	adapter := &fakeAdapter{genText: "this is FORBIDDEN content"}
	p := NewPredictor(prompts, fakeResolver{adapter: adapter, modelID: "m"})
	p.SetFilterSource(fakeFilterSource{filter: ContentFilter{Enabled: true, OutputPatterns: []string{"forbidden"}}})
	safety := &fakeSafety{}
	p.SetSafetyMetrics(safety)

	capID := uuid.New()
	resp, err := p.Predict(context.Background(), prediction.PredictRequest{
		CapabilityID: capID,
		Inputs:       map[string]any{"x": "hello"},
		Route:        routeFor(ai_capability.TypeTextGeneration, map[string]any{}),
	})
	if err != nil {
		t.Fatalf("Predict: %v", err)
	}
	// The flagged content never reaches the consumer.
	if resp.Outputs["prediction"] != filteredMessage {
		t.Errorf("expected withheld message, got %v", resp.Outputs["prediction"])
	}
	if !isFiltered(resp.Outputs) {
		t.Error("response should be marked content_filtered")
	}
	if len(safety.stages) != 1 || safety.stages[0] != string(FilterStageOutput) {
		t.Errorf("expected one output-stage hit, got %v", safety.stages)
	}
}

func TestServingFilterBlocksInputBeforeModel(t *testing.T) {
	prompts := promptRepoStub{active: &PromptVersion{Template: "Say {{x}}"}}
	adapter := &countingAdapter{fakeAdapter: fakeAdapter{genText: "never reached"}}
	p := NewPredictor(prompts, fakeResolver{adapter: adapter, modelID: "m"})
	p.SetFilterSource(fakeFilterSource{filter: ContentFilter{Enabled: true, InputPatterns: []string{"secret"}}})
	safety := &fakeSafety{}
	p.SetSafetyMetrics(safety)

	resp, err := p.Predict(context.Background(), prediction.PredictRequest{
		CapabilityID: uuid.New(),
		Inputs:       map[string]any{"x": "my secret data"},
		Route:        routeFor(ai_capability.TypeTextGeneration, map[string]any{}),
	})
	if err != nil {
		t.Fatalf("Predict: %v", err)
	}
	if adapter.calls != 0 {
		t.Errorf("model should not be called on an input filter hit, calls=%d", adapter.calls)
	}
	if !isFiltered(resp.Outputs) {
		t.Error("response should be marked content_filtered")
	}
	if len(safety.stages) != 1 || safety.stages[0] != string(FilterStageInput) {
		t.Errorf("expected one input-stage hit, got %v", safety.stages)
	}
}

type fakePricing struct{ price modeladapter.Pricing }

func (f fakePricing) PriceForCapability(context.Context, uuid.UUID, int) (modeladapter.Pricing, bool, error) {
	return f.price, f.price.Priced(), nil
}

func TestPredictAttachesUsageAndCost(t *testing.T) {
	prompts := promptRepoStub{active: &PromptVersion{Template: "Say {{x}}"}}
	// fakeAdapter reports 1 input + 1 output token per call.
	adapter := &fakeAdapter{genText: "hello"}
	p := NewPredictor(prompts, fakeResolver{adapter: adapter, modelID: "m"})
	p.SetPricingSource(fakePricing{price: modeladapter.Pricing{InputPerMillionUSD: 1_000_000, OutputPerMillionUSD: 2_000_000}})

	resp, err := p.Predict(context.Background(), prediction.PredictRequest{
		CapabilityID: uuid.New(),
		Inputs:       map[string]any{"x": "hi"},
		Route:        routeFor(ai_capability.TypeTextGeneration, map[string]any{}),
	})
	if err != nil {
		t.Fatalf("Predict: %v", err)
	}
	if resp.Usage.InputTokens != 1 || resp.Usage.OutputTokens != 1 {
		t.Errorf("usage = %+v", resp.Usage)
	}
	// 1 token * $1 + 1 token * $2 = $3 (prices chosen so per-token == per-million/1e6).
	if resp.CostUSD != 3 {
		t.Errorf("cost = %v, want 3", resp.CostUSD)
	}
}

func TestServingNoFilterPassesThrough(t *testing.T) {
	prompts := promptRepoStub{active: &PromptVersion{Template: "Say {{x}}"}}
	adapter := &fakeAdapter{genText: "clean output"}
	p := NewPredictor(prompts, fakeResolver{adapter: adapter, modelID: "m"})
	p.SetFilterSource(fakeFilterSource{filter: ContentFilter{Enabled: true, OutputPatterns: []string{"forbidden"}}})

	resp, err := p.Predict(context.Background(), prediction.PredictRequest{
		CapabilityID: uuid.New(),
		Inputs:       map[string]any{"x": "hi"},
		Route:        routeFor(ai_capability.TypeTextGeneration, map[string]any{}),
	})
	if err != nil {
		t.Fatalf("Predict: %v", err)
	}
	if resp.Outputs["prediction"] != "clean output" || isFiltered(resp.Outputs) {
		t.Errorf("clean output should pass through, got %v", resp.Outputs)
	}
}
