package training

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// FeatureSetVersionRef is the resolved view of a feature set version that the
// remote executor needs to dispatch a job to the Python runtime.
type FeatureSetVersionRef struct {
	StorageKey   string
	TargetColumn string
	ProblemType  string
	// Transforms is the compiled derived-feature program frozen with the
	// feature set version (P-088). The runtime embeds it in the model artifact
	// so serving recomputes derived features the same way. Empty when the
	// feature set defines no transforms.
	Transforms map[string]any
}

// VersionResolver resolves a feature set version id into the ref the training
// worker needs. Implemented by an adapter over the feature engineering service
// in cmd/aiforge to keep the modules decoupled.
type VersionResolver interface {
	ResolveFeatureSetVersion(ctx context.Context, fsvID uuid.UUID) (FeatureSetVersionRef, error)
}

// StorageConfig is the S3-compatible config forwarded to the Python runtime so
// it can read the source CSV and write the artifact.
type StorageConfig struct {
	Endpoint  string
	AccessKey string
	SecretKey string
	Bucket    string
	Region    string
}

// RemoteExecutor dispatches a training job to the Python training runtime over
// HTTP (P-041). It implements Executor.
type RemoteExecutor struct {
	runtimeURL string
	resolver   VersionResolver
	storage    StorageConfig
	client     *http.Client
}

// NewRemoteExecutor builds an executor that POSTs /train to runtimeURL.
func NewRemoteExecutor(runtimeURL string, resolver VersionResolver, storage StorageConfig) *RemoteExecutor {
	return &RemoteExecutor{
		runtimeURL: strings.TrimRight(runtimeURL, "/"),
		resolver:   resolver,
		storage:    storage,
		client:     &http.Client{Timeout: 30 * time.Minute},
	}
}

type trainRequest struct {
	JobID        string         `json:"job_id"`
	WorkspaceID  string         `json:"workspace_id"`
	Algorithm    string         `json:"algorithm"`
	ProblemType  string         `json:"problem_type"`
	TargetColumn string         `json:"target_column"`
	Hyperparams  map[string]any `json:"hyperparams,omitempty"`
	SourceKey    string         `json:"source_key"`
	ArtifactKey  string         `json:"artifact_key"`
	Storage      storageModel   `json:"storage"`
	Transforms   map[string]any `json:"transforms,omitempty"`
}

type storageModel struct {
	Endpoint  string `json:"endpoint"`
	AccessKey string `json:"access_key"`
	SecretKey string `json:"secret_key"`
	Bucket    string `json:"bucket"`
	Region    string `json:"region"`
}

type trainResponse struct {
	JobID       string         `json:"job_id"`
	Metrics     map[string]any `json:"metrics"`
	ArtifactKey string         `json:"artifact_key"`
}

type errorResponse struct {
	Detail string `json:"detail"`
}

// Execute dispatches the job to the Python runtime and returns its result.
func (e *RemoteExecutor) Execute(ctx context.Context, job *Job) (*Result, error) {
	if e.runtimeURL == "" {
		return nil, domerr.New(domerr.CodeInternal, "training runtime URL is not configured")
	}
	ref, err := e.resolver.ResolveFeatureSetVersion(ctx, job.FeatureSetVersionID)
	if err != nil {
		return nil, err
	}
	if ref.StorageKey == "" {
		return nil, domerr.New(domerr.CodeNotFound, "feature set version has no materialized storage key")
	}
	artifactKey := fmt.Sprintf("models/%s/%s/artifact.bin", job.WorkspaceID, job.ID)
	payload := trainRequest{
		JobID:        job.ID.String(),
		WorkspaceID:  job.WorkspaceID.String(),
		Algorithm:    job.Algorithm,
		ProblemType:  ref.ProblemType,
		TargetColumn: ref.TargetColumn,
		Hyperparams:  job.Hyperparams,
		SourceKey:    ref.StorageKey,
		ArtifactKey:  artifactKey,
		Transforms:   ref.Transforms,
		Storage: storageModel{
			Endpoint: e.storage.Endpoint, AccessKey: e.storage.AccessKey,
			SecretKey: e.storage.SecretKey, Bucket: e.storage.Bucket, Region: e.storage.Region,
		},
	}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.runtimeURL+"/train", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("training: call runtime: %w", err)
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
	var out trainResponse
	if err := json.Unmarshal(respBody, &out); err != nil {
		return nil, fmt.Errorf("training: decode runtime response: %w", err)
	}
	return &Result{Metrics: out.Metrics, ArtifactKey: out.ArtifactKey}, nil
}
