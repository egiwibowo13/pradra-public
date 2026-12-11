package prediction

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

func TestRemotePredictor_ShapesOutputsPerContract(t *testing.T) {
	var gotReq predictRuntimeRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/predict" {
			t.Errorf("path = %s, want /predict", r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&gotReq)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(predictRuntimeResponse{
			Prediction:    "mechanical",
			Probabilities: map[string]float64{"mechanical": 0.8, "electrical": 0.2},
		})
	}))
	defer srv.Close()

	p := NewRemotePredictor(srv.URL, StorageConfig{Bucket: "aiforge"})
	capID := uuid.New()
	resp, err := p.Predict(context.Background(), PredictRequest{
		CapabilityID: capID,
		Inputs:       map[string]any{"temperature": 90.0},
		Route: Route{
			ArtifactRef:  "models/ws/job/artifact.bin",
			OutputSchema: map[string]any{"outputs": []any{map[string]any{"name": "failure_class", "type": "string"}}},
		},
	})
	if err != nil {
		t.Fatalf("Predict: %v", err)
	}
	// Artifact key + inputs forwarded to the runtime.
	if gotReq.ArtifactKey != "models/ws/job/artifact.bin" {
		t.Fatalf("artifact_key = %q", gotReq.ArtifactKey)
	}
	if gotReq.Inputs["temperature"] != 90.0 {
		t.Fatalf("inputs not forwarded: %+v", gotReq.Inputs)
	}
	// Prediction mapped onto the contract's output field name.
	if resp.Outputs["failure_class"] != "mechanical" {
		t.Fatalf("outputs = %+v, want failure_class=mechanical", resp.Outputs)
	}
	if _, ok := resp.Outputs["probabilities"]; !ok {
		t.Fatalf("probabilities not attached: %+v", resp.Outputs)
	}
}

func TestRemotePredictor_DefaultsFieldName(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(predictRuntimeResponse{Prediction: 3.14})
	}))
	defer srv.Close()

	p := NewRemotePredictor(srv.URL, StorageConfig{Bucket: "aiforge"})
	resp, err := p.Predict(context.Background(), PredictRequest{
		CapabilityID: uuid.New(),
		Route:        Route{ArtifactRef: "a.bin"}, // no output contract
	})
	if err != nil {
		t.Fatalf("Predict: %v", err)
	}
	if resp.Outputs["prediction"] != 3.14 {
		t.Fatalf("outputs = %+v, want prediction=3.14", resp.Outputs)
	}
}

func TestRemotePredictor_RuntimeError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(runtimeError{Detail: "bad feature layout"})
	}))
	defer srv.Close()

	p := NewRemotePredictor(srv.URL, StorageConfig{Bucket: "aiforge"})
	_, err := p.Predict(context.Background(), PredictRequest{Route: Route{ArtifactRef: "a.bin"}})
	if err == nil {
		t.Fatal("expected error from runtime 400")
	}
}

func TestRemotePredictor_MissingArtifact(t *testing.T) {
	p := NewRemotePredictor("http://unused", StorageConfig{})
	_, err := p.Predict(context.Background(), PredictRequest{Route: Route{}})
	if err == nil {
		t.Fatal("expected error when artifact ref is empty")
	}
}
