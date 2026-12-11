package modeladapter

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

// mockDoer returns a canned response and captures the last request so a test can
// assert on the body and headers the adapter built.
type mockDoer struct {
	status  int
	body    string
	lastReq *http.Request
	lastRaw string
	err     error
}

func (m *mockDoer) Do(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		raw, _ := io.ReadAll(req.Body)
		m.lastRaw = string(raw)
	}
	m.lastReq = req
	if m.err != nil {
		return nil, m.err
	}
	return &http.Response{
		StatusCode: m.status,
		Body:       io.NopCloser(strings.NewReader(m.body)),
		Header:     make(http.Header),
	}, nil
}

func newAdapter(t *testing.T, provider Provider, cfg AdapterConfig, key string, doer httpDoer) Adapter {
	t.Helper()
	ma := &ModelAdapter{Provider: provider, Name: "test", ModelIdentifier: "m", Config: cfg}
	a, err := buildAdapter(ma, Credential{APIKey: key}, doer)
	if err != nil {
		t.Fatalf("buildAdapter: %v", err)
	}
	return a
}

func TestAnthropicGenerate(t *testing.T) {
	doer := &mockDoer{status: 200, body: `{
		"model":"claude-opus-4-8",
		"content":[{"type":"text","text":"hello"}],
		"usage":{"input_tokens":5,"output_tokens":2}
	}`}
	a := newAdapter(t, ProviderAnthropic, AdapterConfig{}, "sk-secret", doer)

	res, err := a.Generate(context.Background(), GenerateRequest{
		ModelIdentifier: "claude-opus-4-8",
		System:          "be terse",
		Prompt:          "hi",
	})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if res.Text != "hello" {
		t.Errorf("text = %q, want hello", res.Text)
	}
	if res.ModelIdentifier != "claude-opus-4-8" {
		t.Errorf("model = %q", res.ModelIdentifier)
	}
	if res.Usage.InputTokens != 5 || res.Usage.OutputTokens != 2 {
		t.Errorf("usage = %+v", res.Usage)
	}
	// The API key must ride in the header, never the body.
	if got := doer.lastReq.Header.Get("x-api-key"); got != "sk-secret" {
		t.Errorf("x-api-key header = %q", got)
	}
	if strings.Contains(doer.lastRaw, "sk-secret") {
		t.Error("API key leaked into request body")
	}
	if !strings.Contains(doer.lastRaw, `"system":"be terse"`) {
		t.Errorf("system not sent: %s", doer.lastRaw)
	}
}

func TestAnthropicEmbedUnsupported(t *testing.T) {
	a := newAdapter(t, ProviderAnthropic, AdapterConfig{}, "k", &mockDoer{status: 200})
	if _, err := a.Embed(context.Background(), EmbedRequest{Inputs: []string{"x"}}); err == nil {
		t.Fatal("expected embeddings-unsupported error")
	}
}

func TestOpenAIGenerate(t *testing.T) {
	doer := &mockDoer{status: 200, body: `{
		"model":"gpt-4o",
		"choices":[{"message":{"content":"world"}}],
		"usage":{"prompt_tokens":3,"completion_tokens":4}
	}`}
	a := newAdapter(t, ProviderOpenAI, AdapterConfig{}, "sk-openai", doer)
	res, err := a.Generate(context.Background(), GenerateRequest{ModelIdentifier: "gpt-4o", Prompt: "hi"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if res.Text != "world" {
		t.Errorf("text = %q", res.Text)
	}
	if got := doer.lastReq.Header.Get("Authorization"); got != "Bearer sk-openai" {
		t.Errorf("auth header = %q", got)
	}
}

func TestOpenAIEmbedCountMismatch(t *testing.T) {
	// One vector for two inputs must be an error, never a silent mispairing.
	doer := &mockDoer{status: 200, body: `{"model":"e","data":[{"embedding":[0.1]}],"usage":{"prompt_tokens":1}}`}
	a := newAdapter(t, ProviderOpenAI, AdapterConfig{}, "k", doer)
	if _, err := a.Embed(context.Background(), EmbedRequest{ModelIdentifier: "e", Inputs: []string{"a", "b"}}); err == nil {
		t.Fatal("expected count-mismatch error")
	}
}

func TestProviderErrorDoesNotLeakKey(t *testing.T) {
	doer := &mockDoer{status: 401, body: `{"error":"unauthorized"}`}
	a := newAdapter(t, ProviderOpenAI, AdapterConfig{}, "sk-should-not-appear", doer)
	_, err := a.Generate(context.Background(), GenerateRequest{ModelIdentifier: "gpt-4o", Prompt: "hi"})
	if err == nil {
		t.Fatal("expected provider error")
	}
	if strings.Contains(err.Error(), "sk-should-not-appear") {
		t.Errorf("API key leaked into error: %v", err)
	}
}

func TestSelfHostedGenerateUsesBaseURL(t *testing.T) {
	doer := &mockDoer{status: 200, body: `{"model":"llama","text":"ok","usage":{"input_tokens":1,"output_tokens":1}}`}
	a := newAdapter(t, ProviderSelfHosted, AdapterConfig{BaseURL: "http://infer.local"}, "", doer)
	res, err := a.Generate(context.Background(), GenerateRequest{ModelIdentifier: "llama", Prompt: "hi"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if res.Text != "ok" {
		t.Errorf("text = %q", res.Text)
	}
	if got := doer.lastReq.URL.String(); got != "http://infer.local/generate" {
		t.Errorf("url = %q", got)
	}
}

func TestBuildAdapterRefusesKeylessClosedProvider(t *testing.T) {
	ma := &ModelAdapter{Provider: ProviderOpenAI, Name: "x", ModelIdentifier: "gpt-4o"}
	if _, err := buildAdapter(ma, Credential{}, &mockDoer{}); err == nil {
		t.Fatal("expected error building keyless openai adapter")
	}
}
