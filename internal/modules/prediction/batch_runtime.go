package prediction

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// BatchRowResult is the outcome of scoring one record. Exactly one of Error or
// Prediction is meaningful: a row that could not be scored (bad derived
// feature, unparseable value) carries an Error and does not fail its chunk.
type BatchRowResult struct {
	Prediction    any                `json:"prediction"`
	Probabilities map[string]float64 `json:"probabilities,omitempty"`
	Error         string             `json:"error,omitempty"`
}

// BatchPredictor scores a chunk of rows against one model artifact. Rows are
// returned index-aligned with the input.
//
// referenceTime is the job's frozen reference time (P-081), forwarded to the
// runtime so derived features (P-088) resolve to the same instant for every row
// of a job regardless of when the chunk happens to run.
type BatchPredictor interface {
	PredictBatch(ctx context.Context, artifactKey string, rows []map[string]any, referenceTime time.Time) ([]BatchRowResult, error)
}

// RemoteBatchPredictor dispatches chunks to the Python runtime's /predict-batch
// endpoint (P-081). It implements BatchPredictor.
type RemoteBatchPredictor struct {
	runtimeURL string
	storage    StorageConfig
	client     *http.Client
}

// NewRemoteBatchPredictor builds a batch predictor against runtimeURL. The
// timeout is far longer than the real-time predictor's: a chunk carries up to
// batchChunkSize rows and is throughput-bound, not latency-bound (docs/15:
// "Separate Real-Time and Batch Capacity").
func NewRemoteBatchPredictor(runtimeURL string, storage StorageConfig) *RemoteBatchPredictor {
	return &RemoteBatchPredictor{
		runtimeURL: strings.TrimRight(runtimeURL, "/"),
		storage:    storage,
		client:     &http.Client{Timeout: 5 * time.Minute},
	}
}

type predictBatchRuntimeRequest struct {
	ArtifactKey   string           `json:"artifact_key"`
	Rows          []map[string]any `json:"rows"`
	Storage       storageModel     `json:"storage"`
	ReferenceTime string           `json:"reference_time"`
}

type predictBatchRuntimeResponse struct {
	Rows []BatchRowResult `json:"rows"`
}

// PredictBatch posts one chunk and returns its per-row results.
func (p *RemoteBatchPredictor) PredictBatch(ctx context.Context, artifactKey string, rows []map[string]any, referenceTime time.Time) ([]BatchRowResult, error) {
	if p.runtimeURL == "" {
		return nil, ErrPredictorUnavailable
	}
	if artifactKey == "" {
		return nil, domerr.New(domerr.CodeInvalidInput, "deployment has no model artifact to serve")
	}
	if len(rows) == 0 {
		return nil, nil
	}
	payload := predictBatchRuntimeRequest{
		ArtifactKey: artifactKey,
		Rows:        rows,
		Storage: storageModel{
			Endpoint: p.storage.Endpoint, AccessKey: p.storage.AccessKey,
			SecretKey: p.storage.SecretKey, Bucket: p.storage.Bucket, Region: p.storage.Region,
		},
		ReferenceTime: referenceTime.UTC().Format(time.RFC3339),
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("batch prediction: marshal chunk: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.runtimeURL+"/predict-batch", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := p.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("batch prediction: call runtime: %w", err)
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
		return nil, domerr.New(domerr.CodeInternal, "batch inference failed: "+msg)
	}
	var out predictBatchRuntimeResponse
	if err := json.Unmarshal(respBody, &out); err != nil {
		return nil, fmt.Errorf("batch prediction: decode runtime response: %w", err)
	}
	// A short response would silently pair predictions with the wrong input
	// rows once the results are written next to their inputs in the output CSV.
	if len(out.Rows) != len(rows) {
		return nil, domerr.New(domerr.CodeInternal,
			fmt.Sprintf("batch inference returned %d results for %d rows", len(out.Rows), len(rows)))
	}
	return out.Rows, nil
}
