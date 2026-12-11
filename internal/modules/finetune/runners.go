package finetune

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
)

// httpDoer is the transport seam that makes the self-hosted runner offline-
// testable: production wires *http.Client, tests wire a mock.
type httpDoer interface {
	Do(*http.Request) (*http.Response, error)
}

// ── self-hosted path ─────────────────────────────────────────────────────────

// SelfHostedRunner dispatches a LoRA/QLoRA fine-tune to the Python training
// runtime over a small JSON contract and returns the served model identifier +
// the object-storage key of the produced adapter weights. The runtime does the
// GPU work and writes the artifact; the Go control plane only orchestrates —
// the same split as classic training (P-040).
type SelfHostedRunner struct {
	baseURL string
	doer    httpDoer
}

// NewSelfHostedRunner builds a runner posting to baseURL (the training runtime).
// A nil doer selects a default client with a long timeout — a fine-tune is slow.
func NewSelfHostedRunner(baseURL string, doer httpDoer) *SelfHostedRunner {
	if doer == nil {
		doer = &http.Client{Timeout: fineTuneTimeout}
	}
	return &SelfHostedRunner{baseURL: strings.TrimRight(baseURL, "/"), doer: doer}
}

func (r *SelfHostedRunner) Run(ctx context.Context, job *Job, dataRef string) (Outcome, error) {
	body := map[string]any{
		"job_id":       job.ID.String(),
		"base_model":   job.BaseModelIdentifier,
		"dataset_ref":  dataRef,
		"workspace_id": job.WorkspaceID.String(),
		"hyperparams":  job.Hyperparams,
	}
	buf, err := json.Marshal(body)
	if err != nil {
		return Outcome{}, fmt.Errorf("finetune: encode self-hosted request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.baseURL+"/fine-tune", bytes.NewReader(buf))
	if err != nil {
		return Outcome{}, fmt.Errorf("finetune: build self-hosted request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.doer.Do(req)
	if err != nil {
		return Outcome{}, fmt.Errorf("finetune: self-hosted runtime request failed: %w", err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Outcome{}, fmt.Errorf("finetune: self-hosted runtime returned %d: %s", resp.StatusCode, truncate(string(respBody), 512))
	}
	var out struct {
		ModelIdentifier string  `json:"model_identifier"`
		ArtifactKey     string  `json:"artifact_key"`
		CostUSD         float64 `json:"cost_usd"`
	}
	if err := json.Unmarshal(respBody, &out); err != nil {
		return Outcome{}, fmt.Errorf("finetune: decode self-hosted response: %w", err)
	}
	if strings.TrimSpace(out.ArtifactKey) == "" {
		return Outcome{}, fmt.Errorf("finetune: self-hosted runtime returned no artifact_key")
	}
	// The served model identifier defaults to the artifact key when the runtime
	// leaves it unset — a self-hosted model is addressed by its weights.
	modelID := out.ModelIdentifier
	if strings.TrimSpace(modelID) == "" {
		modelID = out.ArtifactKey
	}
	return Outcome{
		ResultModelIdentifier: modelID,
		ArtifactKey:           out.ArtifactKey,
		CostUSD:               out.CostUSD,
	}, nil
}

// ── provider path ────────────────────────────────────────────────────────────

// ProviderStartParams is one provider fine-tune submission.
type ProviderStartParams struct {
	OrgID       uuid.UUID
	Provider    string
	BaseModel   string
	DataRef     string
	Hyperparams map[string]any
}

// ProviderStatus is a snapshot of a provider fine-tune job. It is what both Start
// and Poll return, so a backend that finishes synchronously can report a terminal
// status straight from Start.
type ProviderStatus struct {
	ProviderJobID   string
	Done            bool
	Succeeded       bool
	ModelIdentifier string
	CostUSD         float64
	Error           string
}

// ProviderFineTuner is the provider-side fine-tune backend: submit a job, then
// poll it to completion. Implemented in main over the model adapter registry
// (P-140). Kept behind this seam so the polling loop is offline-testable without
// a real provider.
type ProviderFineTuner interface {
	Start(ctx context.Context, p ProviderStartParams) (ProviderStatus, error)
	Poll(ctx context.Context, providerJobID string) (ProviderStatus, error)
}

// ProviderRunner submits to a provider fine-tune API and polls the job until it
// finishes. The resulting Outcome's model identifier is the provider's fine-tuned
// model id — the portability caveat that P-144's notes say must be stated, not
// hidden: it is recorded on the job's experiment record.
type ProviderRunner struct {
	backend      ProviderFineTuner
	pollInterval time.Duration
	now          func() time.Time
}

// NewProviderRunner builds a runner over a provider backend. pollInterval <= 0
// defaults to 15s.
func NewProviderRunner(backend ProviderFineTuner) *ProviderRunner {
	return &ProviderRunner{backend: backend, pollInterval: 15 * time.Second, now: time.Now}
}

// SetPollInterval overrides the poll cadence (tests use a short one).
func (r *ProviderRunner) SetPollInterval(d time.Duration) {
	if d > 0 {
		r.pollInterval = d
	}
}

func (r *ProviderRunner) Run(ctx context.Context, job *Job, dataRef string) (Outcome, error) {
	st, err := r.backend.Start(ctx, ProviderStartParams{
		OrgID:       job.OrgID,
		Provider:    job.Provider,
		BaseModel:   job.BaseModelIdentifier,
		DataRef:     dataRef,
		Hyperparams: job.Hyperparams,
	})
	if err != nil {
		return Outcome{}, err
	}

	t := time.NewTicker(r.pollInterval)
	defer t.Stop()
	for !st.Done {
		select {
		case <-ctx.Done():
			// Surface the provider job id even on cancellation so the record can
			// point at the still-running provider-side job.
			return Outcome{ProviderJobID: st.ProviderJobID, CostUSD: st.CostUSD}, ctx.Err()
		case <-t.C:
		}
		if st, err = r.backend.Poll(ctx, st.ProviderJobID); err != nil {
			return Outcome{ProviderJobID: st.ProviderJobID, CostUSD: st.CostUSD}, err
		}
	}

	out := Outcome{
		ProviderJobID:         st.ProviderJobID,
		ResultModelIdentifier: st.ModelIdentifier,
		CostUSD:               st.CostUSD,
	}
	if !st.Succeeded {
		msg := st.Error
		if msg == "" {
			msg = "provider fine-tune did not succeed"
		}
		return out, fmt.Errorf("%s", msg)
	}
	return out, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
