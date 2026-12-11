package modeladapter

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestAnthropicGenerateStream(t *testing.T) {
	doer := &mockDoer{status: 200, body: strings.Join([]string{
		`event: message_start`,
		`data: {"type":"message_start","message":{"model":"claude-opus-4-8","usage":{"input_tokens":11,"output_tokens":0}}}`,
		``,
		`data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"Hello"}}`,
		``,
		`data: {"type":"content_block_delta","delta":{"type":"text_delta","text":" world"}}`,
		``,
		`data: {"type":"message_delta","usage":{"output_tokens":7}}`,
		``,
		`data: {"type":"message_stop"}`,
		``,
	}, "\n")}
	a := newAdapter(t, ProviderAnthropic, AdapterConfig{}, "k", doer)

	var deltas []string
	res, err := GenerateStreaming(context.Background(), a,
		GenerateRequest{ModelIdentifier: "claude-opus-4-8", Prompt: "hi"},
		func(d string) error { deltas = append(deltas, d); return nil })
	if err != nil {
		t.Fatalf("GenerateStreaming: %v", err)
	}
	if len(deltas) != 2 || deltas[0] != "Hello" || deltas[1] != " world" {
		t.Errorf("deltas = %v", deltas)
	}
	if res.Text != "Hello world" {
		t.Errorf("text = %q", res.Text)
	}
	// Usage is assembled across frames: input at message_start, output at
	// message_delta. Reading only one of them silently under-meters the call.
	if res.Usage.InputTokens != 11 || res.Usage.OutputTokens != 7 {
		t.Errorf("usage = %+v", res.Usage)
	}
	if res.ModelIdentifier != "claude-opus-4-8" {
		t.Errorf("model = %q", res.ModelIdentifier)
	}
	if !strings.Contains(doer.lastRaw, `"stream":true`) {
		t.Errorf("stream flag missing from the request: %s", doer.lastRaw)
	}
}

func TestOpenAIGenerateStream(t *testing.T) {
	doer := &mockDoer{status: 200, body: strings.Join([]string{
		`data: {"model":"gpt-x","choices":[{"delta":{"content":"one"}}]}`,
		``,
		`data: {"model":"gpt-x","choices":[{"delta":{"content":" two"}}]}`,
		``,
		`data: {"model":"gpt-x","choices":[],"usage":{"prompt_tokens":4,"completion_tokens":5}}`,
		``,
		`data: [DONE]`,
		``,
	}, "\n")}
	a := newAdapter(t, ProviderOpenAI, AdapterConfig{}, "k", doer)

	var deltas []string
	res, err := GenerateStreaming(context.Background(), a,
		GenerateRequest{ModelIdentifier: "gpt-x", Prompt: "hi"},
		func(d string) error { deltas = append(deltas, d); return nil })
	if err != nil {
		t.Fatalf("GenerateStreaming: %v", err)
	}
	if res.Text != "one two" || len(deltas) != 2 {
		t.Errorf("text=%q deltas=%v", res.Text, deltas)
	}
	if res.Usage.InputTokens != 4 || res.Usage.OutputTokens != 5 {
		t.Errorf("usage = %+v (include_usage must be requested, or a streamed call meters nothing)", res.Usage)
	}
	if !strings.Contains(doer.lastRaw, `"include_usage":true`) {
		t.Errorf("include_usage missing: %s", doer.lastRaw)
	}
}

// A backend without streaming is not an error: the whole answer arrives as one
// delta, so the endpoint still serves — it just does not type.
func TestNonStreamingAdapterDegradesToOneDelta(t *testing.T) {
	doer := &mockDoer{status: 200, body: `{"model":"m","text":"whole answer","usage":{"input_tokens":2,"output_tokens":3}}`}
	a := newAdapter(t, ProviderSelfHosted, AdapterConfig{BaseURL: "http://runtime"}, "", doer)
	if SupportsStreaming(a) {
		t.Fatal("the self-hosted adapter must not claim streaming it cannot do")
	}

	var deltas []string
	res, err := GenerateStreaming(context.Background(), a,
		GenerateRequest{ModelIdentifier: "m", Prompt: "hi"},
		func(d string) error { deltas = append(deltas, d); return nil })
	if err != nil {
		t.Fatalf("GenerateStreaming: %v", err)
	}
	if len(deltas) != 1 || deltas[0] != "whole answer" {
		t.Errorf("deltas = %v", deltas)
	}
	if res.Usage.OutputTokens != 3 {
		t.Errorf("usage lost in the degraded path: %+v", res.Usage)
	}
}

// An aborted stream still returns the tokens observed so far: a caller that
// stopped the stream itself has already spent them.
func TestStreamAbortReturnsPartialUsage(t *testing.T) {
	doer := &mockDoer{status: 200, body: strings.Join([]string{
		`data: {"type":"message_start","message":{"model":"m","usage":{"input_tokens":9}}}`,
		``,
		`data: {"type":"content_block_delta","delta":{"text":"a"}}`,
		``,
		`data: {"type":"content_block_delta","delta":{"text":"b"}}`,
		``,
	}, "\n")}
	a := newAdapter(t, ProviderAnthropic, AdapterConfig{}, "k", doer)

	stop := errors.New("stop")
	res, err := GenerateStreaming(context.Background(), a, GenerateRequest{ModelIdentifier: "m"},
		func(string) error { return stop })
	if !errors.Is(err, stop) {
		t.Fatalf("expected the callback error to surface, got %v", err)
	}
	if res.Usage.InputTokens != 9 {
		t.Errorf("partial usage dropped: %+v", res.Usage)
	}
}

// A provider error on a stream reports like a provider error on a call, rather
// than as an empty successful stream.
func TestStreamProviderErrorSurfaces(t *testing.T) {
	doer := &mockDoer{status: 429, body: `{"error":{"message":"slow down"}}`}
	a := newAdapter(t, ProviderOpenAI, AdapterConfig{}, "k", doer)
	_, err := GenerateStreaming(context.Background(), a, GenerateRequest{ModelIdentifier: "m"},
		func(string) error { return nil })
	var perr *providerError
	if !errors.As(err, &perr) || perr.Status != 429 {
		t.Fatalf("expected a provider error, got %v", err)
	}
}
