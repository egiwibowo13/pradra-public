package prediction

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// ErrPredictorUnavailable is returned when no inference runtime is wired
// (before P-062 is deployed). The handler maps it to 503 MODEL_UNAVAILABLE so
// callers know the route exists and validated their input but inference is not
// serving.
var ErrPredictorUnavailable = errors.New("prediction runtime not configured")

// Predictor runs inference for a validated request. The RemotePredictor
// implementation dispatches to the Python inference runtime (load model,
// transform input, predict).
type Predictor interface {
	Predict(ctx context.Context, req PredictRequest) (*PredictResponse, error)
}

// StorageConfig is the S3-compatible config forwarded to the Python runtime so
// it can read the model artifact.
type StorageConfig struct {
	Endpoint  string
	AccessKey string
	SecretKey string
	Bucket    string
	Region    string
}

// RemotePredictor dispatches a prediction to the Python inference runtime over
// HTTP (P-062). It implements Predictor.
type RemotePredictor struct {
	runtimeURL string
	storage    StorageConfig
	client     *http.Client
}

// NewRemotePredictor builds a predictor that POSTs /predict to runtimeURL. The
// timeout bounds inference latency so a slow runtime does not hold connections.
func NewRemotePredictor(runtimeURL string, storage StorageConfig) *RemotePredictor {
	return &RemotePredictor{
		runtimeURL: strings.TrimRight(runtimeURL, "/"),
		storage:    storage,
		client:     &http.Client{Timeout: 10 * time.Second},
	}
}

type predictRuntimeRequest struct {
	ArtifactKey string         `json:"artifact_key"`
	Inputs      map[string]any `json:"inputs"`
	Storage     storageModel   `json:"storage"`
}

type storageModel struct {
	Endpoint  string `json:"endpoint"`
	AccessKey string `json:"access_key"`
	SecretKey string `json:"secret_key"`
	Bucket    string `json:"bucket"`
	Region    string `json:"region"`
}

type predictRuntimeResponse struct {
	Prediction    any                `json:"prediction"`
	Probabilities map[string]float64 `json:"probabilities"`
}

type runtimeError struct {
	Detail string `json:"detail"`
}

// Predict sends the request to the runtime and shapes the raw prediction into
// the capability's output contract.
func (p *RemotePredictor) Predict(ctx context.Context, req PredictRequest) (*PredictResponse, error) {
	if p.runtimeURL == "" {
		return nil, ErrPredictorUnavailable
	}
	if req.Route.ArtifactRef == "" {
		return nil, domerr.New(domerr.CodeInvalidInput, "deployment has no model artifact to serve")
	}
	payload := predictRuntimeRequest{
		ArtifactKey: req.Route.ArtifactRef,
		Inputs:      req.Inputs,
		Storage: storageModel{
			Endpoint: p.storage.Endpoint, AccessKey: p.storage.AccessKey,
			SecretKey: p.storage.SecretKey, Bucket: p.storage.Bucket, Region: p.storage.Region,
		},
	}
	body, _ := json.Marshal(payload)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.runtimeURL+"/predict", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := p.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("prediction: call runtime: %w", err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		var re runtimeError
		_ = json.Unmarshal(respBody, &re)
		msg := re.Detail
		if msg == "" {
			msg = fmt.Sprintf("runtime returned status %d", resp.StatusCode)
		}
		return nil, domerr.New(domerr.CodeInternal, "inference failed: "+msg)
	}
	var out predictRuntimeResponse
	if err := json.Unmarshal(respBody, &out); err != nil {
		return nil, fmt.Errorf("prediction: decode runtime response: %w", err)
	}
	return &PredictResponse{
		CapabilityID: req.CapabilityID,
		Outputs:      shapeOutputs(req.Route.OutputSchema, out.Prediction, out.Probabilities),
	}, nil
}

// shapeOutputs maps the runtime's raw prediction onto the capability output
// contract: the prediction is placed under the first declared output field
// name (or "prediction" when the contract declares none), and class
// probabilities, when present, are attached under "probabilities".
func shapeOutputs(outputSchema map[string]any, prediction any, probabilities map[string]float64) map[string]any {
	field := primaryOutputField(outputSchema)
	out := map[string]any{field: prediction}
	if len(probabilities) > 0 {
		out["probabilities"] = probabilities
	}
	return out
}

// primaryOutputField returns the first declared output field name from an
// output schema, defaulting to "prediction". The contract vocabulary lives in
// ai_capability (P-089), so drift detection reads the prediction back out of
// history under exactly the key the serving path wrote it under.
func primaryOutputField(outputSchema map[string]any) string {
	return ai_capability.PrimaryOutputField(outputSchema)
}
