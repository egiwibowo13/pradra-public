package prediction

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

type recordedSpend struct {
	capabilityID uuid.UUID
	usage        TokenUsage
	cost         float64
}

type fakeGuard struct {
	checkErr error
	recorded []recordedSpend
}

func (g *fakeGuard) Check(context.Context, uuid.UUID) error { return g.checkErr }
func (g *fakeGuard) Record(capID uuid.UUID, usage TokenUsage, cost float64) {
	g.recorded = append(g.recorded, recordedSpend{capID, usage, cost})
}

// meteredPredictor returns fixed usage + cost so the service can forward it.
type meteredPredictor struct{ called int }

func (p *meteredPredictor) Predict(_ context.Context, req PredictRequest) (*PredictResponse, error) {
	p.called++
	return &PredictResponse{
		CapabilityID: req.CapabilityID,
		Outputs:      map[string]any{"prediction": "ok"},
		Usage:        TokenUsage{InputTokens: 12, OutputTokens: 8},
		CostUSD:      0.03,
	}, nil
}

func generativeCap() *ai_capability.Capability {
	return &ai_capability.Capability{
		Type:         ai_capability.TypeTextGeneration,
		InputSchema:  map[string]any{"inputs": []any{map[string]any{"name": "q", "type": "string", "required": true}}},
		OutputSchema: map[string]any{},
	}
}

func newGenSvc(t *testing.T, pred Predictor, guard BudgetGuard) (*Service, uuid.UUID) {
	t.Helper()
	svc := NewService()
	svc.SetCapabilitySource(&fakeCaps{cap: generativeCap()})
	svc.SetPredictor(pred)
	svc.SetBudgetGuard(guard)
	capID := uuid.New()
	if err := svc.Register(context.Background(), capID, uuid.New(), "/api/v1/predict/"+capID.String(), ""); err != nil {
		t.Fatalf("Register: %v", err)
	}
	return svc, capID
}

func TestBudgetExhaustedBlocksBeforeInference(t *testing.T) {
	pred := &meteredPredictor{}
	guard := &fakeGuard{checkErr: domerr.New(domerr.CodeRateLimited, "budget exhausted")}
	svc, capID := newGenSvc(t, pred, guard)

	_, err := svc.Predict(context.Background(), capID, map[string]any{"q": "hi"}, nil)
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeRateLimited {
		t.Fatalf("expected 429, got %v", err)
	}
	if pred.called != 0 {
		t.Errorf("inference must not run when the budget is exhausted, called=%d", pred.called)
	}
	if len(guard.recorded) != 0 {
		t.Errorf("no spend should be recorded on a blocked request")
	}
}

func TestSpendRecordedOnSuccess(t *testing.T) {
	pred := &meteredPredictor{}
	guard := &fakeGuard{}
	svc, capID := newGenSvc(t, pred, guard)

	if _, err := svc.Predict(context.Background(), capID, map[string]any{"q": "hi"}, nil); err != nil {
		t.Fatalf("Predict: %v", err)
	}
	if len(guard.recorded) != 1 {
		t.Fatalf("expected one recorded spend, got %d", len(guard.recorded))
	}
	got := guard.recorded[0]
	if got.usage.Total() != 20 || got.cost != 0.03 {
		t.Errorf("recorded spend = %+v", got)
	}
}

func TestClassicPredictionNotBudgeted(t *testing.T) {
	// A non-generative capability is never gated or metered.
	pred := &echoPredictor{}
	guard := &fakeGuard{checkErr: domerr.New(domerr.CodeRateLimited, "would block")}
	svc := NewService()
	svc.SetCapabilitySource(&fakeCaps{cap: contractCap()})
	svc.SetPredictor(pred)
	svc.SetBudgetGuard(guard)
	capID := uuid.New()
	if err := svc.Register(context.Background(), capID, uuid.New(), "/api/v1/predict/"+capID.String(), "models/x/y.bin"); err != nil {
		t.Fatalf("Register: %v", err)
	}

	if _, err := svc.Predict(context.Background(), capID, map[string]any{"age": 42.0}, nil); err != nil {
		t.Fatalf("classic prediction should not be blocked: %v", err)
	}
	if pred.called != 1 || len(guard.recorded) != 0 {
		t.Errorf("classic path was budgeted: called=%d recorded=%d", pred.called, len(guard.recorded))
	}
}
