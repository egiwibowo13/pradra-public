package generative

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	"github.com/aiforge/aiforge/internal/modules/modeladapter"
	"github.com/aiforge/aiforge/internal/modules/prediction"
)

// The generative predictor must satisfy the streaming seam; if it stops doing
// so the stream endpoint degrades to "runtime unavailable" at runtime, which is
// exactly the kind of failure a compile-time assertion should catch instead.
var _ prediction.StreamPredictor = (*Predictor)(nil)

// streamingAdapter is a fakeAdapter that also streams, emitting the canned text
// in fixed-size chunks so tests can drive a specific split.
type streamingAdapter struct {
	fakeAdapter
	chunks []string
	calls  int
}

func (a *streamingAdapter) GenerateStream(_ context.Context, req modeladapter.GenerateRequest,
	onDelta func(string) error) (modeladapter.GenerateResult, error) {
	a.calls++
	a.lastReq = req
	var full strings.Builder
	for _, c := range a.chunks {
		full.WriteString(c)
		if err := onDelta(c); err != nil {
			return modeladapter.GenerateResult{
				ModelIdentifier: req.ModelIdentifier, Text: full.String(),
				Usage: modeladapter.TokenUsage{InputTokens: 3, OutputTokens: 4},
			}, err
		}
	}
	return modeladapter.GenerateResult{
		ModelIdentifier: req.ModelIdentifier, Text: full.String(),
		Usage: modeladapter.TokenUsage{InputTokens: 3, OutputTokens: 4},
	}, nil
}

// recordingSink captures the event order a client would have observed.
type recordingSink struct {
	phases []string
	deltas []string
	failAt int // 1-based delta index to fail on; 0 never fails
}

func (s *recordingSink) State(phase string) error {
	s.phases = append(s.phases, phase)
	return nil
}

func (s *recordingSink) Delta(text string) error {
	s.deltas = append(s.deltas, text)
	if s.failAt > 0 && len(s.deltas) >= s.failAt {
		return errors.New("client gone")
	}
	return nil
}

func (s *recordingSink) text() string { return strings.Join(s.deltas, "") }

func TestPredictStreamEmitsDeltasAndStoresWhatWasSent(t *testing.T) {
	prompts := promptRepoStub{active: &PromptVersion{Template: "Say hi to {{name}}"}}
	adapter := &streamingAdapter{chunks: []string{"Hi ", "Ada", "!"}}
	p := NewPredictor(prompts, fakeResolver{adapter: adapter, modelID: "claude-opus-4-8"})

	sink := &recordingSink{}
	resp, err := p.PredictStream(context.Background(), prediction.PredictRequest{
		CapabilityID: uuid.New(),
		Inputs:       map[string]any{"name": "Ada"},
		Route:        routeFor(ai_capability.TypeTextGeneration, map[string]any{}),
	}, sink)
	if err != nil {
		t.Fatalf("PredictStream: %v", err)
	}
	if len(sink.deltas) != 3 {
		t.Errorf("expected 3 deltas, got %d (%v)", len(sink.deltas), sink.deltas)
	}
	if got := resp.Outputs["prediction"]; got != "Hi Ada!" {
		t.Errorf("outputs = %v, want %q", got, "Hi Ada!")
	}
	// The persisted answer IS the concatenation of what the client received.
	if resp.Outputs["prediction"] != sink.text() {
		t.Errorf("stored %v != sent %q", resp.Outputs["prediction"], sink.text())
	}
	if resp.Usage.OutputTokens != 4 {
		t.Errorf("usage not carried through: %+v", resp.Usage)
	}
	if len(sink.phases) == 0 || sink.phases[len(sink.phases)-1] != "generating" {
		t.Errorf("expected a generating phase, got %v", sink.phases)
	}
}

// An adapter that cannot stream still serves the endpoint — as one delta.
func TestPredictStreamDegradesForNonStreamingAdapter(t *testing.T) {
	prompts := promptRepoStub{active: &PromptVersion{Template: "x"}}
	adapter := &fakeAdapter{genText: "the whole answer at once"}
	p := NewPredictor(prompts, fakeResolver{adapter: adapter, modelID: "m"})

	sink := &recordingSink{}
	resp, err := p.PredictStream(context.Background(), prediction.PredictRequest{
		CapabilityID: uuid.New(),
		Route:        routeFor(ai_capability.TypeTextGeneration, map[string]any{}),
	}, sink)
	if err != nil {
		t.Fatalf("PredictStream: %v", err)
	}
	if len(sink.deltas) != 1 || sink.deltas[0] != "the whole answer at once" {
		t.Fatalf("expected exactly one delta with the whole answer, got %v", sink.deltas)
	}
	if resp.Outputs["prediction"] != sink.text() {
		t.Errorf("stored %v != sent %q", resp.Outputs["prediction"], sink.text())
	}
}

// The input filter runs before the model, on the stream too: zero tokens, and
// the only delta is the same fixed replacement the JSON endpoint returns.
func TestPredictStreamInputFilterBlocksBeforeTheModel(t *testing.T) {
	prompts := promptRepoStub{active: &PromptVersion{Template: "{{x}}"}}
	adapter := &streamingAdapter{chunks: []string{"never generated"}}
	p := NewPredictor(prompts, fakeResolver{adapter: adapter, modelID: "m"})
	p.SetFilterSource(fakeFilterSource{filter: ContentFilter{Enabled: true, InputPatterns: []string{"secret"}}})

	sink := &recordingSink{}
	resp, err := p.PredictStream(context.Background(), prediction.PredictRequest{
		CapabilityID: uuid.New(),
		Inputs:       map[string]any{"x": "tell me the secret"},
		Route:        routeFor(ai_capability.TypeTextGeneration, map[string]any{}),
	}, sink)
	if err != nil {
		t.Fatalf("PredictStream: %v", err)
	}
	if adapter.calls != 0 {
		t.Error("the model was called despite an input-filter hit")
	}
	if len(sink.deltas) != 1 || sink.deltas[0] != filteredMessage {
		t.Errorf("expected one withheld delta, got %v", sink.deltas)
	}
	if !isFiltered(resp.Outputs) {
		t.Error("response should be marked content_filtered")
	}
}

// End to end through the predictor: a pattern split across two provider chunks
// is withheld, and the stored answer equals what the client received.
func TestPredictStreamWithholdsSplitPattern(t *testing.T) {
	prompts := promptRepoStub{active: &PromptVersion{Template: "x"}}
	adapter := &streamingAdapter{chunks: []string{"safe prefix, then forb", "idden material follows"}}
	p := NewPredictor(prompts, fakeResolver{adapter: adapter, modelID: "m"})
	p.SetFilterSource(fakeFilterSource{filter: ContentFilter{Enabled: true, OutputPatterns: []string{"forbidden"}}})
	safety := &fakeSafety{}
	p.SetSafetyMetrics(safety)

	sink := &recordingSink{}
	resp, err := p.PredictStream(context.Background(), prediction.PredictRequest{
		CapabilityID: uuid.New(),
		Route:        routeFor(ai_capability.TypeTextGeneration, map[string]any{}),
	}, sink)
	if err != nil {
		t.Fatalf("PredictStream: %v", err)
	}
	if strings.Contains(sink.text(), "forbidden") {
		t.Errorf("flagged text reached the client: %q", sink.text())
	}
	if !isFiltered(resp.Outputs) {
		t.Error("response should be marked content_filtered")
	}
	if got := resp.Outputs["prediction"]; got != sink.text() {
		t.Errorf("stored %q != sent %q", got, sink.text())
	}
	if len(safety.stages) != 1 || safety.stages[0] != string(FilterStageOutput) {
		t.Errorf("expected one output-stage hit, got %v", safety.stages)
	}
	// Tokens observed before the abort are still booked: an aborted stream is
	// spend, not a freebie.
	if resp.Usage.OutputTokens == 0 {
		t.Error("usage observed before the abort was dropped")
	}
}

// A vanished consumer stops generation instead of paying for text nobody reads.
func TestPredictStreamStopsWhenTheClientIsGone(t *testing.T) {
	prompts := promptRepoStub{active: &PromptVersion{Template: "x"}}
	adapter := &streamingAdapter{chunks: []string{"one", "two", "three"}}
	p := NewPredictor(prompts, fakeResolver{adapter: adapter, modelID: "m"})

	sink := &recordingSink{failAt: 1}
	_, err := p.PredictStream(context.Background(), prediction.PredictRequest{
		CapabilityID: uuid.New(),
		Route:        routeFor(ai_capability.TypeTextGeneration, map[string]any{}),
	}, sink)
	if err == nil {
		t.Fatal("expected the sink failure to surface")
	}
	if len(sink.deltas) != 1 {
		t.Errorf("generation continued after the client left: %v", sink.deltas)
	}
}

// An embedding capability is refused rather than served a fake typing effect.
func TestPredictStreamRefusesEmbedding(t *testing.T) {
	prompts := promptRepoStub{active: &PromptVersion{Template: "x"}}
	p := NewPredictor(prompts, fakeResolver{adapter: &fakeAdapter{}, modelID: "m"})
	_, err := p.PredictStream(context.Background(), prediction.PredictRequest{
		CapabilityID: uuid.New(),
		Route:        routeFor(ai_capability.TypeEmbedding, map[string]any{}),
	}, &recordingSink{})
	if err == nil {
		t.Fatal("expected embedding streaming to be refused")
	}
}
