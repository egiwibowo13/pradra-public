package evaluation

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/aiforge/aiforge/internal/modules/model_registry"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// StorageConfig is the S3-compatible config forwarded to the Python runtime
// so it can read the feature CSV and the model artifact.
type StorageConfig struct {
	Endpoint  string
	AccessKey string
	SecretKey string
	Bucket    string
	Region    string
}

// RemoteEvaluator dispatches an evaluation to the Python runtime over HTTP
// (POST /evaluate). It implements Evaluator.
type RemoteEvaluator struct {
	runtimeURL string
	storage    StorageConfig
	client     *http.Client
}

// NewRemoteEvaluator builds an evaluator that POSTs /evaluate to runtimeURL.
func NewRemoteEvaluator(runtimeURL string, storage StorageConfig) *RemoteEvaluator {
	return &RemoteEvaluator{
		runtimeURL: strings.TrimRight(runtimeURL, "/"),
		storage:    storage,
		client:     &http.Client{Timeout: 30 * time.Minute},
	}
}

type evaluateRequest struct {
	EvaluationID string       `json:"evaluation_id"`
	WorkspaceID  string       `json:"workspace_id"`
	ProblemType  string       `json:"problem_type"`
	TargetColumn string       `json:"target_column"`
	SourceKey    string       `json:"source_key"`
	ArtifactKey  string       `json:"artifact_key"`
	Split        Split        `json:"split"`
	Storage      storageModel `json:"storage"`
}

type storageModel struct {
	Endpoint  string `json:"endpoint"`
	AccessKey string `json:"access_key"`
	SecretKey string `json:"secret_key"`
	Bucket    string `json:"bucket"`
	Region    string `json:"region"`
}

type evaluateResponse struct {
	EvaluationID string         `json:"evaluation_id"`
	Report       map[string]any `json:"report"`
}

type errorResponse struct {
	Detail string `json:"detail"`
}

// Evaluate dispatches the evaluation to the Python runtime and returns the
// report it produced.
func (e *RemoteEvaluator) Evaluate(ctx context.Context, job *Job, model *model_registry.Model, ref FeatureSetVersionRef) (map[string]any, error) {
	if e.runtimeURL == "" {
		return nil, domerr.New(domerr.CodeInternal, "evaluation runtime URL is not configured")
	}
	payload := evaluateRequest{
		EvaluationID: job.ID.String(),
		WorkspaceID:  job.WorkspaceID.String(),
		ProblemType:  ref.ProblemType,
		TargetColumn: ref.TargetColumn,
		SourceKey:    ref.StorageKey,
		ArtifactKey:  model.ArtifactRef,
		Split:        job.Split,
		Storage: storageModel{
			Endpoint: e.storage.Endpoint, AccessKey: e.storage.AccessKey,
			SecretKey: e.storage.SecretKey, Bucket: e.storage.Bucket, Region: e.storage.Region,
		},
	}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.runtimeURL+"/evaluate", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("evaluation: call runtime: %w", err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		var er errorResponse
		_ = json.Unmarshal(respBody, &er)
		msg := er.Detail
		if msg == "" {
			msg = fmt.Sprintf("runtime returned status %d", resp.StatusCode)
		}
		return nil, fmt.Errorf("%s", msg)
	}
	var out evaluateResponse
	if err := json.Unmarshal(respBody, &out); err != nil {
		return nil, fmt.Errorf("evaluation: decode runtime response: %w", err)
	}
	return out.Report, nil
}
