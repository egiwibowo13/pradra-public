package modeladapter

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// httpDoer is the seam that makes provider adapters offline-testable: production
// wires *http.Client, tests wire a mock that returns canned provider responses.
type httpDoer interface {
	Do(*http.Request) (*http.Response, error)
}

// defaultHTTPClient is used when the factory is given no transport. The timeout
// bounds a hung provider call so a serving request cannot stall indefinitely.
func defaultHTTPClient() httpDoer { return &http.Client{Timeout: 60 * time.Second} }

// Default provider API hosts, overridable via AdapterConfig.BaseURL (a gateway
// in front of a provider, or the self-hosted endpoint).
const (
	anthropicDefaultBaseURL = "https://api.anthropic.com"
	anthropicDefaultVersion = "2023-06-01"
	openaiDefaultBaseURL    = "https://api.openai.com"
	// defaultMaxTokens applies when a GenerationConfig leaves it unset. Providers
	// like Anthropic require the field, so a default is not optional.
	defaultMaxTokens = 1024
)

// buildAdapter constructs the runtime Adapter for a stored registry row. cred is
// the decrypted credential (zero when the backend needs none); doer is the HTTP
// transport (nil selects the default client). The API key lives only inside the
// returned adapter and only reaches a request header — never a struct that is
// logged or serialized.
func buildAdapter(ma *ModelAdapter, cred Credential, doer httpDoer) (Adapter, error) {
	if doer == nil {
		doer = defaultHTTPClient()
	}
	if ma.Provider.NeedsAPIKey() && cred.IsZero() {
		return nil, fmt.Errorf("modeladapter: %s adapter %q has no API key configured", ma.Provider, ma.Name)
	}
	base := common{cfg: ma.Config, apiKey: cred.APIKey, doer: doer}
	switch ma.Provider {
	case ProviderAnthropic:
		return &anthropicAdapter{common: base}, nil
	case ProviderOpenAI:
		return &openAIAdapter{common: base}, nil
	case ProviderSelfHosted:
		return &selfHostedAdapter{common: base}, nil
	default:
		return nil, fmt.Errorf("modeladapter: no adapter for provider %q", ma.Provider)
	}
}

// common holds what every HTTP-backed adapter needs. apiKey is unexported and
// never rendered by String/MarshalJSON — it only reaches a request header.
type common struct {
	cfg    AdapterConfig
	apiKey string
	doer   httpDoer
}

func (c common) baseURL(fallback string) string {
	if c.cfg.BaseURL != "" {
		return strings.TrimRight(c.cfg.BaseURL, "/")
	}
	return fallback
}

// postJSON marshals body, applies the caller's headers, sends it, and decodes a
// 2xx JSON response into out. A non-2xx is surfaced as a providerError carrying
// the status and a truncated body — never the request, so the API key (a header,
// not the body) cannot leak into an error string.
func (c common) postJSON(ctx context.Context, url string, headers map[string]string, body, out any) error {
	buf, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("modeladapter: encode request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(buf))
	if err != nil {
		return fmt.Errorf("modeladapter: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range c.cfg.Headers {
		req.Header.Set(k, v)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.doer.Do(req)
	if err != nil {
		return fmt.Errorf("modeladapter: provider request failed: %w", err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &providerError{Status: resp.StatusCode, Body: truncate(string(respBody), 512)}
	}
	if out != nil {
		if err := json.Unmarshal(respBody, out); err != nil {
			return fmt.Errorf("modeladapter: decode provider response: %w", err)
		}
	}
	return nil
}

// providerError is a non-2xx from a backend. It never carries request headers,
// so a leaked error string cannot expose the API key.
type providerError struct {
	Status int
	Body   string
}

func (e *providerError) Error() string {
	return fmt.Sprintf("modeladapter: provider returned %d: %s", e.Status, e.Body)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func maxTokensOr(c GenerationConfig) int {
	if c.MaxTokens > 0 {
		return c.MaxTokens
	}
	return defaultMaxTokens
}

// ── Anthropic (closed) ───────────────────────────────────────────────────────

type anthropicAdapter struct{ common }

func (a *anthropicAdapter) Provider() Provider { return ProviderAnthropic }

func (a *anthropicAdapter) Generate(ctx context.Context, req GenerateRequest) (GenerateResult, error) {
	version := a.cfg.APIVersion
	if version == "" {
		version = anthropicDefaultVersion
	}
	body := map[string]any{
		"model":      req.ModelIdentifier,
		"max_tokens": maxTokensOr(req.Config),
		"messages":   []map[string]any{{"role": "user", "content": req.Prompt}},
	}
	if req.System != "" {
		body["system"] = req.System
	}
	if req.Config.Temperature != nil {
		body["temperature"] = *req.Config.Temperature
	}
	if len(req.Config.Stop) > 0 {
		body["stop_sequences"] = req.Config.Stop
	}
	var out struct {
		Model   string `json:"model"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Usage struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
		} `json:"usage"`
	}
	headers := map[string]string{"x-api-key": a.apiKey, "anthropic-version": version}
	if err := a.postJSON(ctx, a.baseURL(anthropicDefaultBaseURL)+"/v1/messages", headers, body, &out); err != nil {
		return GenerateResult{}, err
	}
	var text strings.Builder
	for _, c := range out.Content {
		if c.Type == "text" {
			text.WriteString(c.Text)
		}
	}
	return GenerateResult{
		ModelIdentifier: firstNonEmpty(out.Model, req.ModelIdentifier),
		Text:            text.String(),
		Usage:           TokenUsage{InputTokens: out.Usage.InputTokens, OutputTokens: out.Usage.OutputTokens},
	}, nil
}

// Embed is unsupported: Anthropic offers no first-party embeddings endpoint.
// Returning an explicit error is correct — silently routing to a different model
// would violate the pin.
func (a *anthropicAdapter) Embed(context.Context, EmbedRequest) (EmbedResult, error) {
	return EmbedResult{}, fmt.Errorf("modeladapter: anthropic adapter does not support embeddings; use a selfhosted or openai embedding adapter")
}

// ── OpenAI (closed) ──────────────────────────────────────────────────────────

type openAIAdapter struct{ common }

func (a *openAIAdapter) Provider() Provider { return ProviderOpenAI }

func (a *openAIAdapter) Generate(ctx context.Context, req GenerateRequest) (GenerateResult, error) {
	messages := make([]map[string]any, 0, 2)
	if req.System != "" {
		messages = append(messages, map[string]any{"role": "system", "content": req.System})
	}
	messages = append(messages, map[string]any{"role": "user", "content": req.Prompt})
	body := map[string]any{
		"model":      req.ModelIdentifier,
		"messages":   messages,
		"max_tokens": maxTokensOr(req.Config),
	}
	if req.Config.Temperature != nil {
		body["temperature"] = *req.Config.Temperature
	}
	if len(req.Config.Stop) > 0 {
		body["stop"] = req.Config.Stop
	}
	var out struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
	}
	headers := map[string]string{"Authorization": "Bearer " + a.apiKey}
	if err := a.postJSON(ctx, a.baseURL(openaiDefaultBaseURL)+"/v1/chat/completions", headers, body, &out); err != nil {
		return GenerateResult{}, err
	}
	var text string
	if len(out.Choices) > 0 {
		text = out.Choices[0].Message.Content
	}
	return GenerateResult{
		ModelIdentifier: firstNonEmpty(out.Model, req.ModelIdentifier),
		Text:            text,
		Usage:           TokenUsage{InputTokens: out.Usage.PromptTokens, OutputTokens: out.Usage.CompletionTokens},
	}, nil
}

func (a *openAIAdapter) Embed(ctx context.Context, req EmbedRequest) (EmbedResult, error) {
	body := map[string]any{"model": req.ModelIdentifier, "input": req.Inputs}
	var out struct {
		Model string `json:"model"`
		Data  []struct {
			Embedding []float64 `json:"embedding"`
		} `json:"data"`
		Usage struct {
			PromptTokens int `json:"prompt_tokens"`
		} `json:"usage"`
	}
	headers := map[string]string{"Authorization": "Bearer " + a.apiKey}
	if err := a.postJSON(ctx, a.baseURL(openaiDefaultBaseURL)+"/v1/embeddings", headers, body, &out); err != nil {
		return EmbedResult{}, err
	}
	// A short response would silently pair vectors with the wrong inputs.
	if len(out.Data) != len(req.Inputs) {
		return EmbedResult{}, fmt.Errorf("modeladapter: openai returned %d embeddings for %d inputs", len(out.Data), len(req.Inputs))
	}
	vecs := make([][]float64, len(out.Data))
	for i := range out.Data {
		vecs[i] = out.Data[i].Embedding
	}
	return EmbedResult{
		ModelIdentifier: firstNonEmpty(out.Model, req.ModelIdentifier),
		Vectors:         vecs,
		Usage:           TokenUsage{InputTokens: out.Usage.PromptTokens},
	}, nil
}

// ── Self-hosted (open weights, Inference Plane) ──────────────────────────────

// selfHostedAdapter talks to an open-weight model served from the Inference
// Plane over a small neutral JSON contract. The choice for data that must not
// leave the platform; no external credential is required, though a gateway key
// may be supplied via config Headers.
type selfHostedAdapter struct{ common }

func (a *selfHostedAdapter) Provider() Provider { return ProviderSelfHosted }

func (a *selfHostedAdapter) Generate(ctx context.Context, req GenerateRequest) (GenerateResult, error) {
	body := map[string]any{
		"model":      req.ModelIdentifier,
		"system":     req.System,
		"prompt":     req.Prompt,
		"max_tokens": maxTokensOr(req.Config),
		"stop":       req.Config.Stop,
	}
	if req.Config.Temperature != nil {
		body["temperature"] = *req.Config.Temperature
	}
	var out struct {
		Model string `json:"model"`
		Text  string `json:"text"`
		Usage struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := a.postJSON(ctx, a.baseURL("")+"/generate", nil, body, &out); err != nil {
		return GenerateResult{}, err
	}
	return GenerateResult{
		ModelIdentifier: firstNonEmpty(out.Model, req.ModelIdentifier),
		Text:            out.Text,
		Usage:           TokenUsage{InputTokens: out.Usage.InputTokens, OutputTokens: out.Usage.OutputTokens},
	}, nil
}

func (a *selfHostedAdapter) Embed(ctx context.Context, req EmbedRequest) (EmbedResult, error) {
	body := map[string]any{"model": req.ModelIdentifier, "inputs": req.Inputs}
	var out struct {
		Model   string      `json:"model"`
		Vectors [][]float64 `json:"vectors"`
		Usage   struct {
			InputTokens int `json:"input_tokens"`
		} `json:"usage"`
	}
	if err := a.postJSON(ctx, a.baseURL("")+"/embed", nil, body, &out); err != nil {
		return EmbedResult{}, err
	}
	if len(out.Vectors) != len(req.Inputs) {
		return EmbedResult{}, fmt.Errorf("modeladapter: self-hosted runtime returned %d embeddings for %d inputs", len(out.Vectors), len(req.Inputs))
	}
	return EmbedResult{
		ModelIdentifier: firstNonEmpty(out.Model, req.ModelIdentifier),
		Vectors:         out.Vectors,
		Usage:           TokenUsage{InputTokens: out.Usage.InputTokens},
	}, nil
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}
