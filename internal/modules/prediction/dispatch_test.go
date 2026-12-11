package prediction

import (
	"context"
	"testing"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
)

type tagPredictor struct{ tag string }

func (p tagPredictor) Predict(context.Context, PredictRequest) (*PredictResponse, error) {
	return &PredictResponse{Outputs: map[string]any{"backend": p.tag}}, nil
}

func TestDispatchRoutesByType(t *testing.T) {
	d := NewDispatchPredictor(tagPredictor{"ml"}, tagPredictor{"gen"})

	classic, _ := d.Predict(context.Background(), PredictRequest{Route: Route{Type: ai_capability.TypeClassification}})
	if classic.Outputs["backend"] != "ml" {
		t.Errorf("classic routed to %v", classic.Outputs["backend"])
	}

	gen, _ := d.Predict(context.Background(), PredictRequest{Route: Route{Type: ai_capability.TypeSummarization}})
	if gen.Outputs["backend"] != "gen" {
		t.Errorf("generative routed to %v", gen.Outputs["backend"])
	}
}

func TestDispatchNilBackendUnavailable(t *testing.T) {
	d := NewDispatchPredictor(nil, nil)
	if _, err := d.Predict(context.Background(), PredictRequest{Route: Route{Type: ai_capability.TypeRegression}}); err != ErrPredictorUnavailable {
		t.Fatalf("want ErrPredictorUnavailable, got %v", err)
	}
}
