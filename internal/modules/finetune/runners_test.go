package finetune

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) Do(r *http.Request) (*http.Response, error) { return f(r) }

func jsonResp(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Body:       io.NopCloser(strings.NewReader(body)),
		Header:     http.Header{"Content-Type": []string{"application/json"}},
	}
}

func testJob() *Job {
	return &Job{
		ID: uuid.New(), OrgID: uuid.New(), WorkspaceID: uuid.New(),
		BaseModelIdentifier: "llama-3-8b", Provider: "selfhosted",
		Hyperparams: map[string]any{"epochs": 3},
	}
}

// ── self-hosted runner ───────────────────────────────────────────────────────

func TestSelfHostedRunnerSuccess(t *testing.T) {
	var gotURL string
	doer := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		gotURL = r.URL.String()
		return jsonResp(200, `{"model_identifier":"ft-local-1","artifact_key":"weights/ft.bin","cost_usd":2.0}`), nil
	})
	runner := NewSelfHostedRunner("http://runtime:9000/", doer)
	out, err := runner.Run(context.Background(), testJob(), "datasets/v1.jsonl")
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if gotURL != "http://runtime:9000/fine-tune" {
		t.Fatalf("unexpected URL: %s", gotURL)
	}
	if out.ResultModelIdentifier != "ft-local-1" || out.ArtifactKey != "weights/ft.bin" || out.CostUSD != 2.0 {
		t.Fatalf("unexpected outcome: %+v", out)
	}
}

func TestSelfHostedRunnerDefaultsModelToArtifactKey(t *testing.T) {
	doer := roundTripFunc(func(*http.Request) (*http.Response, error) {
		return jsonResp(200, `{"artifact_key":"weights/ft.bin"}`), nil
	})
	out, err := NewSelfHostedRunner("http://runtime", doer).Run(context.Background(), testJob(), "ref")
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if out.ResultModelIdentifier != "weights/ft.bin" {
		t.Fatalf("want model to default to artifact key, got %q", out.ResultModelIdentifier)
	}
}

func TestSelfHostedRunnerMissingArtifactFails(t *testing.T) {
	doer := roundTripFunc(func(*http.Request) (*http.Response, error) {
		return jsonResp(200, `{"model_identifier":"x"}`), nil
	})
	_, err := NewSelfHostedRunner("http://runtime", doer).Run(context.Background(), testJob(), "ref")
	if err == nil {
		t.Fatal("expected failure when no artifact_key is returned")
	}
}

func TestSelfHostedRunnerNon2xxFails(t *testing.T) {
	doer := roundTripFunc(func(*http.Request) (*http.Response, error) {
		return jsonResp(500, `boom`), nil
	})
	_, err := NewSelfHostedRunner("http://runtime", doer).Run(context.Background(), testJob(), "ref")
	if err == nil {
		t.Fatal("expected failure on 500")
	}
}

// ── provider runner ──────────────────────────────────────────────────────────

type fakeBackend struct {
	startJobID string
	startErr   error
	// polls is consumed in order; the last one should be terminal.
	polls   []ProviderStatus
	pollErr error
	pollN   int
}

func (b *fakeBackend) Start(context.Context, ProviderStartParams) (ProviderStatus, error) {
	if b.startErr != nil {
		return ProviderStatus{}, b.startErr
	}
	return ProviderStatus{ProviderJobID: b.startJobID}, nil
}

func (b *fakeBackend) Poll(context.Context, string) (ProviderStatus, error) {
	if b.pollErr != nil {
		return ProviderStatus{ProviderJobID: b.startJobID}, b.pollErr
	}
	st := b.polls[b.pollN]
	if b.pollN < len(b.polls)-1 {
		b.pollN++
	}
	return st, nil
}

func TestProviderRunnerPollsToSuccess(t *testing.T) {
	backend := &fakeBackend{
		startJobID: "ftjob_123",
		polls: []ProviderStatus{
			{ProviderJobID: "ftjob_123"},
			{ProviderJobID: "ftjob_123", Done: true, Succeeded: true, ModelIdentifier: "ft:gpt:xyz", CostUSD: 12.0},
		},
	}
	runner := NewProviderRunner(backend)
	runner.SetPollInterval(time.Millisecond)
	out, err := runner.Run(context.Background(), testJob(), "ref")
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if out.ResultModelIdentifier != "ft:gpt:xyz" || out.ProviderJobID != "ftjob_123" || out.CostUSD != 12.0 {
		t.Fatalf("unexpected outcome: %+v", out)
	}
}

func TestProviderRunnerFailedJobSurfacesError(t *testing.T) {
	backend := &fakeBackend{
		startJobID: "ftjob_9",
		polls: []ProviderStatus{
			{ProviderJobID: "ftjob_9", Done: true, Succeeded: false, Error: "invalid training file", CostUSD: 0.5},
		},
	}
	runner := NewProviderRunner(backend)
	runner.SetPollInterval(time.Millisecond)
	out, err := runner.Run(context.Background(), testJob(), "ref")
	if err == nil {
		t.Fatal("expected error for a failed provider job")
	}
	// Even on failure the provider job id and cost are surfaced for the record.
	if out.ProviderJobID != "ftjob_9" || out.CostUSD != 0.5 {
		t.Fatalf("failed job should still report id/cost: %+v", out)
	}
}

func TestProviderRunnerStartErrorPropagates(t *testing.T) {
	runner := NewProviderRunner(&fakeBackend{startErr: errors.New("auth failed")})
	runner.SetPollInterval(time.Millisecond)
	if _, err := runner.Run(context.Background(), testJob(), "ref"); err == nil {
		t.Fatal("expected start error to propagate")
	}
}
