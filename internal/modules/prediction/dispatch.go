package prediction

import "context"

// DispatchPredictor routes a validated request to the right backend by
// capability type: generative capabilities (P-141) go to the generative
// predictor (LLM adapter + prompt), everything else to the classic ML inference
// runtime (P-062). The prediction service sees one Predictor; the caller sees
// one endpoint. This is where "a REST consumer cannot tell a classifier from an
// LLM" is actually enforced.
type DispatchPredictor struct {
	ml         Predictor
	generative Predictor
}

// NewDispatchPredictor builds a dispatcher. Either backend may be nil: a nil
// backend for a routed type yields ErrPredictorUnavailable rather than a panic,
// so a control plane wired for only one of the two still serves the other.
func NewDispatchPredictor(ml, generative Predictor) *DispatchPredictor {
	return &DispatchPredictor{ml: ml, generative: generative}
}

// Predict dispatches on the route's capability type.
func (d *DispatchPredictor) Predict(ctx context.Context, req PredictRequest) (*PredictResponse, error) {
	backend := d.ml
	if req.Route.Type.IsGenerative() {
		backend = d.generative
	}
	if backend == nil {
		return nil, ErrPredictorUnavailable
	}
	return backend.Predict(ctx, req)
}
