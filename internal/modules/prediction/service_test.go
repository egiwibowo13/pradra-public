package prediction

import (
	"context"
	stderrors "errors"
	"testing"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// fakeCaps returns a fixed capability contract for any id.
type fakeCaps struct {
	cap *ai_capability.Capability
	err error
}

func (f *fakeCaps) Get(ctx context.Context, id uuid.UUID) (*ai_capability.Capability, error) {
	if f.err != nil {
		return nil, f.err
	}
	c := *f.cap
	c.ID = id
	return &c, nil
}

// echoPredictor returns the inputs back as outputs so tests can assert the
// request reached inference.
type echoPredictor struct{ called int }

func (p *echoPredictor) Predict(ctx context.Context, req PredictRequest) (*PredictResponse, error) {
	p.called++
	return &PredictResponse{CapabilityID: req.CapabilityID, Outputs: req.Inputs}, nil
}

func contractCap() *ai_capability.Capability {
	return &ai_capability.Capability{
		InputSchema: map[string]any{"inputs": []any{
			map[string]any{"name": "age", "type": "number", "required": true},
			map[string]any{"name": "label", "type": "string", "required": false},
		}},
		OutputSchema: map[string]any{"outputs": []any{
			map[string]any{"name": "score", "type": "number"},
		}},
	}
}

func newSvc(t *testing.T, pred Predictor) (*Service, uuid.UUID) {
	t.Helper()
	svc := NewService()
	svc.SetCapabilitySource(&fakeCaps{cap: contractCap()})
	if pred != nil {
		svc.SetPredictor(pred)
	}
	capID := uuid.New()
	if err := svc.Register(context.Background(), capID, uuid.New(), "/api/v1/predict/"+capID.String(), "models/x/y.bin"); err != nil {
		t.Fatalf("Register: %v", err)
	}
	return svc, capID
}

func TestPredict_ValidRoutedToInference(t *testing.T) {
	pred := &echoPredictor{}
	svc, capID := newSvc(t, pred)

	resp, err := svc.Predict(context.Background(), capID, map[string]any{"age": 42.0, "label": "x"}, nil)
	if err != nil {
		t.Fatalf("Predict: %v", err)
	}
	if pred.called != 1 {
		t.Fatalf("predictor called %d times, want 1", pred.called)
	}
	if resp.Outputs["age"] != 42.0 {
		t.Fatalf("outputs did not reach inference: %+v", resp.Outputs)
	}
}

func TestPredict_MissingRequired422(t *testing.T) {
	svc, capID := newSvc(t, &echoPredictor{})

	_, err := svc.Predict(context.Background(), capID, map[string]any{"label": "x"}, nil)
	var verr *ValidationError
	if !stderrors.As(err, &verr) {
		t.Fatalf("err = %v, want ValidationError", err)
	}
	if len(verr.Details) != 1 || verr.Details[0].Field != "inputs.age" {
		t.Fatalf("details = %+v, want inputs.age required", verr.Details)
	}
}

func TestPredict_WrongType422(t *testing.T) {
	svc, capID := newSvc(t, &echoPredictor{})

	_, err := svc.Predict(context.Background(), capID, map[string]any{"age": "not-a-number"}, nil)
	var verr *ValidationError
	if !stderrors.As(err, &verr) {
		t.Fatalf("err = %v, want ValidationError", err)
	}
	if verr.Details[0].Issue != "must be a number" {
		t.Fatalf("issue = %q, want must be a number", verr.Details[0].Issue)
	}
}

func TestPredict_UnknownCapability404(t *testing.T) {
	svc, _ := newSvc(t, &echoPredictor{})

	_, err := svc.Predict(context.Background(), uuid.New(), map[string]any{"age": 1.0}, nil)
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("err = %v, want not_found", err)
	}
}

func TestPredict_NoPredictorUnavailable(t *testing.T) {
	svc, capID := newSvc(t, nil) // no predictor wired

	_, err := svc.Predict(context.Background(), capID, map[string]any{"age": 1.0}, nil)
	if !stderrors.Is(err, ErrPredictorUnavailable) {
		t.Fatalf("err = %v, want ErrPredictorUnavailable", err)
	}
}

func TestDeregisterRemovesRoute(t *testing.T) {
	svc, capID := newSvc(t, &echoPredictor{})

	if err := svc.Deregister(context.Background(), capID); err != nil {
		t.Fatalf("Deregister: %v", err)
	}
	_, err := svc.Predict(context.Background(), capID, map[string]any{"age": 1.0}, nil)
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("err = %v, want not_found after deregister", err)
	}
	if got := len(svc.Routes()); got != 0 {
		t.Fatalf("routes = %d, want 0", got)
	}
}

func TestRegisterMissingCapabilityPropagates(t *testing.T) {
	svc := NewService()
	svc.SetCapabilitySource(&fakeCaps{err: domerr.New(domerr.CodeNotFound, "capability not found")})
	err := svc.Register(context.Background(), uuid.New(), uuid.New(), "/api/v1/predict/x", "models/x/y.bin")
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("err = %v, want not_found", err)
	}
}
