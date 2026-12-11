package training

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
	"github.com/aiforge/aiforge/internal/pkg/queue"
)

// stubResolver returns a fixed ref.
type stubResolver struct {
	ref FeatureSetVersionRef
	err error
}

func (s *stubResolver) ResolveFeatureSetVersion(ctx context.Context, fsvID uuid.UUID) (FeatureSetVersionRef, error) {
	if s.err != nil {
		return FeatureSetVersionRef{}, s.err
	}
	return s.ref, nil
}

func newJob() *Job {
	return &Job{
		ID: uuid.New(), WorkspaceID: uuid.New(), FeatureSetVersionID: uuid.New(),
		Algorithm: "logistic_regression", Hyperparams: map[string]any{"C": 1.0},
	}
}

func TestRemoteExecutorSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/train" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		var req trainRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Algorithm != "logistic_regression" || req.SourceKey != "fs/v1/f.csv" {
			t.Errorf("payload mismatch: %+v", req)
		}
		if req.Storage.Bucket != "aiforge" {
			t.Errorf("storage bucket not forwarded: %+v", req.Storage)
		}
		_ = json.NewEncoder(w).Encode(trainResponse{
			JobID: req.JobID, Metrics: map[string]any{"accuracy": 0.9},
			ArtifactKey: req.ArtifactKey,
		})
	}))
	defer srv.Close()

	exec := NewRemoteExecutor(srv.URL, &stubResolver{ref: FeatureSetVersionRef{
		StorageKey: "fs/v1/f.csv", TargetColumn: "target", ProblemType: "classification",
	}}, StorageConfig{Bucket: "aiforge"})
	res, err := exec.Execute(context.Background(), newJob())
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if res.Metrics["accuracy"] != 0.9 {
		t.Errorf("metrics = %+v", res.Metrics)
	}
	if res.ArtifactKey == "" {
		t.Error("artifact key empty")
	}
}

func TestRemoteExecutorRuntimeFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(errorResponse{Detail: "unknown algorithm"})
	}))
	defer srv.Close()
	exec := NewRemoteExecutor(srv.URL, &stubResolver{ref: FeatureSetVersionRef{StorageKey: "k"}}, StorageConfig{})
	_, err := exec.Execute(context.Background(), newJob())
	if err == nil || err.Error() != "unknown algorithm" {
		t.Fatalf("expected 'unknown algorithm' error, got %v", err)
	}
}

func TestRemoteExecutorResolverError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	exec := NewRemoteExecutor(srv.URL, &stubResolver{err: domerr.New(domerr.CodeNotFound, "no such version")}, StorageConfig{})
	_, err := exec.Execute(context.Background(), newJob())
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("expected not-found, got %v", err)
	}
}

func TestRemoteExecutorEmptyStorageKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	exec := NewRemoteExecutor(srv.URL, &stubResolver{ref: FeatureSetVersionRef{StorageKey: ""}}, StorageConfig{})
	_, err := exec.Execute(context.Background(), newJob())
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("expected not-found for empty storage key, got %v", err)
	}
}

func TestRemoteExecutorNoURL(t *testing.T) {
	exec := NewRemoteExecutor("", &stubResolver{}, StorageConfig{})
	_, err := exec.Execute(context.Background(), newJob())
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeInternal {
		t.Fatalf("expected internal error for empty URL, got %v", err)
	}
}

// Integration-style: wire the remote executor into the service worker with a
// mock runtime, verify end-to-end submit → succeeded with real metrics.
func TestWorkerWithRemoteExecutor(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(trainResponse{
			Metrics: map[string]any{"accuracy": 0.77}, ArtifactKey: "models/x/y.bin",
		})
	}))
	defer srv.Close()
	r := newFakeRepo()
	q := queue.NewInProcess()
	exec := NewRemoteExecutor(srv.URL, &stubResolver{ref: FeatureSetVersionRef{
		StorageKey: "fs/v1/f.csv", TargetColumn: "target", ProblemType: "classification",
	}}, StorageConfig{})
	svc := NewService(r, q, exec, "jobs")
	stop, err := svc.StartWorker()
	if err != nil {
		t.Fatalf("StartWorker: %v", err)
	}
	t.Cleanup(func() { _ = stop(); _ = q.Close() })
	j, err := svc.Submit(context.Background(), SubmitInput{
		WorkspaceID: uuid.New(), FeatureSetVersionID: uuid.New(), Algorithm: "logistic_regression",
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	waitForStatus(t, svc, j.ID, StatusSucceeded, 2*time.Second)
	got, _ := svc.Get(context.Background(), j.ID)
	if got.Result["metrics"] == nil {
		t.Fatal("result metrics not populated from remote runtime")
	}
	m := got.Result["metrics"].(map[string]any)
	if m["accuracy"] != 0.77 {
		t.Errorf("accuracy = %v, want 0.77", m["accuracy"])
	}
	if got.Result["artifact_key"] != "models/x/y.bin" {
		t.Errorf("artifact_key = %v", got.Result["artifact_key"])
	}
}
