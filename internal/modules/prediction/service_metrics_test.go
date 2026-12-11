package prediction

import (
	"context"
	stderrors "errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

type observation struct {
	deployment string
	capability string
	status     string
	latency    time.Duration
}

type fakeMetrics struct{ calls []observation }

func (f *fakeMetrics) Observe(deploymentID, capabilityID, status string, latency time.Duration) {
	f.calls = append(f.calls, observation{deploymentID, capabilityID, status, latency})
}

type errPredictor struct{}

func (errPredictor) Predict(ctx context.Context, req PredictRequest) (*PredictResponse, error) {
	return nil, stderrors.New("inference boom")
}

// metricsSvc wires a service with a captured deployment id and a fake recorder.
func metricsSvc(t *testing.T, pred Predictor) (*Service, *fakeMetrics, uuid.UUID, uuid.UUID) {
	t.Helper()
	svc := NewService()
	svc.SetCapabilitySource(&fakeCaps{cap: contractCap()})
	if pred != nil {
		svc.SetPredictor(pred)
	}
	m := &fakeMetrics{}
	svc.SetMetrics(m)
	capID, depID := uuid.New(), uuid.New()
	if err := svc.Register(context.Background(), capID, depID, "/api/v1/predict/"+capID.String(), "models/x/y.bin"); err != nil {
		t.Fatalf("Register: %v", err)
	}
	return svc, m, capID, depID
}

func TestPredictMetrics_Success(t *testing.T) {
	svc, m, capID, depID := metricsSvc(t, &echoPredictor{})

	if _, err := svc.Predict(context.Background(), capID, map[string]any{"age": 1.0}, nil); err != nil {
		t.Fatalf("Predict: %v", err)
	}
	if len(m.calls) != 1 {
		t.Fatalf("observations = %d, want 1", len(m.calls))
	}
	got := m.calls[0]
	if got.status != statusSuccess {
		t.Errorf("status = %q, want success", got.status)
	}
	if got.deployment != depID.String() || got.capability != capID.String() {
		t.Errorf("labels = %s/%s, want %s/%s", got.deployment, got.capability, depID, capID)
	}
}

func TestPredictMetrics_Invalid(t *testing.T) {
	svc, m, capID, _ := metricsSvc(t, &echoPredictor{})

	// Missing required "age" fails contract validation before inference.
	_, _ = svc.Predict(context.Background(), capID, map[string]any{"label": "x"}, nil)
	if len(m.calls) != 1 || m.calls[0].status != statusInvalid {
		t.Fatalf("calls = %+v, want one invalid", m.calls)
	}
}

func TestPredictMetrics_Unavailable(t *testing.T) {
	svc, m, capID, _ := metricsSvc(t, nil) // no predictor

	_, _ = svc.Predict(context.Background(), capID, map[string]any{"age": 1.0}, nil)
	if len(m.calls) != 1 || m.calls[0].status != statusUnavailable {
		t.Fatalf("calls = %+v, want one unavailable", m.calls)
	}
}

func TestPredictMetrics_Error(t *testing.T) {
	svc, m, capID, _ := metricsSvc(t, errPredictor{})

	_, _ = svc.Predict(context.Background(), capID, map[string]any{"age": 1.0}, nil)
	if len(m.calls) != 1 || m.calls[0].status != statusError {
		t.Fatalf("calls = %+v, want one error", m.calls)
	}
}

func TestPredictMetrics_UnknownCapabilityNotCounted(t *testing.T) {
	svc, m, _, _ := metricsSvc(t, &echoPredictor{})

	// No live route → no deployment to attribute; must not record a metric.
	_, _ = svc.Predict(context.Background(), uuid.New(), map[string]any{"age": 1.0}, nil)
	if len(m.calls) != 0 {
		t.Fatalf("observations = %d, want 0 for unknown capability", len(m.calls))
	}
}
