package modeladapter

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Streaming generation (P-205).
//
// Streaming is OPTIONAL per adapter. A backend that cannot stream is not an
// error: GenerateStreaming falls back to one Generate call and hands the whole
// answer over as a single delta, so a capability pinned to a non-streaming model
// still serves the streaming endpoint — with no typing effect, which is a
// degradation the caller can see, rather than a failure it must handle.
//
// There is deliberately NO cross-provider fallback here. Once a delta has
// reached the client, retrying against another provider would duplicate text,
// and a different provider would also break the exact-model pin (P-140) that
// anchors lineage. A transient failure is retried inside one adapter or it ends
// the stream as an error.

// StreamingAdapter is implemented by adapters whose backend streams tokens.
// Callers type-assert for it rather than requiring it, exactly as they do for
// FineTuner.
type StreamingAdapter interface {
	Adapter
	// GenerateStream emits each text chunk through onDelta as it arrives and
	// returns the completed result (full text + usage + the exact model that
	// answered). An onDelta error aborts the stream and is returned as-is, so a
	// caller can stop generation when its own consumer went away.
	GenerateStream(ctx context.Context, req GenerateRequest, onDelta func(string) error) (GenerateResult, error)
}

// GenerateStreaming streams from a when it supports it, and otherwise degrades
// to a single delta carrying the whole answer.
func GenerateStreaming(ctx context.Context, a Adapter, req GenerateRequest, onDelta func(string) error) (GenerateResult, error) {
	if sa, ok := a.(StreamingAdapter); ok {
		return sa.GenerateStream(ctx, req, onDelta)
	}
	res, err := a.Generate(ctx, req)
	if err != nil {
		return GenerateResult{}, err
	}
	if res.Text != "" {
		if derr := onDelta(res.Text); derr != nil {
			// The call already completed and was already billed, so the usage is
			// known and is returned alongside the error: a caller that aborted
			// mid-stream still has to book what it spent.
			return res, derr
		}
	}
	return res, nil
}

// SupportsStreaming reports whether a will really stream (vs. degrade to one
// delta). Used for observability, never to refuse a request.
func SupportsStreaming(a Adapter) bool {
	_, ok := a.(StreamingAdapter)
	return ok
}

// maxSSELine bounds one provider SSE data line. A provider frame is small; the
// cap stops a malformed/hostile upstream from growing an unbounded buffer on the
// serving path.
const maxSSELine = 1 << 20

// postSSE posts body and returns the streaming response body. Unlike postJSON it
// does NOT read the body to completion — that is the whole point — so the caller
// must close it. A non-2xx is drained and surfaced as a providerError, so a
// failed stream reports like a failed call.
func (c common) postSSE(ctx context.Context, url string, headers map[string]string, body any) (io.ReadCloser, error) {
	buf, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("modeladapter: encode request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(buf))
	if err != nil {
		return nil, fmt.Errorf("modeladapter: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	for k, v := range c.cfg.Headers {
		req.Header.Set(k, v)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.doer.Do(req)
	if err != nil {
		return nil, fmt.Errorf("modeladapter: provider request failed: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return nil, &providerError{Status: resp.StatusCode, Body: truncate(string(respBody), 512)}
	}
	return resp.Body, nil
}

// scanSSEData calls fn for every `data:` payload in an SSE body, in order,
// stopping at the sentinel "[DONE]" or at EOF. fn's error aborts the scan.
func scanSSEData(body io.Reader, fn func(payload []byte) error) error {
	sc := bufio.NewScanner(body)
	sc.Buffer(make([]byte, 0, 8192), maxSSELine)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if line == "" || strings.HasPrefix(line, ":") {
			continue
		}
		// Only data lines carry payloads; the `event:` line is redundant here
		// because every provider repeats the type inside the JSON.
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		if err := fn([]byte(payload)); err != nil {
			return err
		}
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("modeladapter: read provider stream: %w", err)
	}
	return nil
}

// ── Anthropic streaming ──────────────────────────────────────────────────────

// GenerateStream streams the Messages API. Text arrives as content_block_delta
// frames; input tokens are known at message_start and output tokens only at
// message_delta, so usage is assembled across frames rather than read from one.
func (a *anthropicAdapter) GenerateStream(ctx context.Context, req GenerateRequest, onDelta func(string) error) (GenerateResult, error) {
	version := a.cfg.APIVersion
	if version == "" {
		version = anthropicDefaultVersion
	}
	body := map[string]any{
		"model":      req.ModelIdentifier,
		"max_tokens": maxTokensOr(req.Config),
		"messages":   []map[string]any{{"role": "user", "content": req.Prompt}},
		"stream":     true,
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
	headers := map[string]string{"x-api-key": a.apiKey, "anthropic-version": version}
	stream, err := a.postSSE(ctx, a.baseURL(anthropicDefaultBaseURL)+"/v1/messages", headers, body)
	if err != nil {
		return GenerateResult{}, err
	}
	defer stream.Close()

	var text strings.Builder
	out := GenerateResult{ModelIdentifier: req.ModelIdentifier}
	serr := scanSSEData(stream, func(payload []byte) error {
		var frame struct {
			Type    string `json:"type"`
			Message struct {
				Model string `json:"model"`
				Usage struct {
					InputTokens  int `json:"input_tokens"`
					OutputTokens int `json:"output_tokens"`
				} `json:"usage"`
			} `json:"message"`
			Delta struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"delta"`
			Usage struct {
				OutputTokens int `json:"output_tokens"`
			} `json:"usage"`
			Error struct {
				Type    string `json:"type"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(payload, &frame); err != nil {
			// A frame we cannot parse is skipped rather than failing a stream
			// that is otherwise delivering text; providers add frame types over
			// time and an unknown one must not break a live answer.
			return nil
		}
		switch frame.Type {
		case "message_start":
			out.ModelIdentifier = firstNonEmpty(frame.Message.Model, req.ModelIdentifier)
			out.Usage.InputTokens = frame.Message.Usage.InputTokens
			out.Usage.OutputTokens = frame.Message.Usage.OutputTokens
		case "content_block_delta":
			if frame.Delta.Text == "" {
				return nil
			}
			text.WriteString(frame.Delta.Text)
			return onDelta(frame.Delta.Text)
		case "message_delta":
			if frame.Usage.OutputTokens > 0 {
				out.Usage.OutputTokens = frame.Usage.OutputTokens
			}
		case "error":
			return fmt.Errorf("modeladapter: anthropic stream error: %s: %s", frame.Error.Type, frame.Error.Message)
		}
		return nil
	})
	// The partial result rides back with the error: a caller that stopped the
	// stream itself (a content-filter hit, a vanished consumer) still spent the
	// tokens counted so far and must be able to book them.
	out.Text = text.String()
	if serr != nil {
		return out, serr
	}
	return out, nil
}

// ── OpenAI streaming ─────────────────────────────────────────────────────────

// GenerateStream streams chat completions. stream_options.include_usage asks
// for a final usage-only chunk — without it a streamed call reports no tokens
// at all, and an unmetered generative call is a budget hole (P-145).
func (a *openAIAdapter) GenerateStream(ctx context.Context, req GenerateRequest, onDelta func(string) error) (GenerateResult, error) {
	messages := make([]map[string]any, 0, 2)
	if req.System != "" {
		messages = append(messages, map[string]any{"role": "system", "content": req.System})
	}
	messages = append(messages, map[string]any{"role": "user", "content": req.Prompt})
	body := map[string]any{
		"model":          req.ModelIdentifier,
		"messages":       messages,
		"max_tokens":     maxTokensOr(req.Config),
		"stream":         true,
		"stream_options": map[string]any{"include_usage": true},
	}
	if req.Config.Temperature != nil {
		body["temperature"] = *req.Config.Temperature
	}
	if len(req.Config.Stop) > 0 {
		body["stop"] = req.Config.Stop
	}
	headers := map[string]string{"Authorization": "Bearer " + a.apiKey}
	stream, err := a.postSSE(ctx, a.baseURL(openaiDefaultBaseURL)+"/v1/chat/completions", headers, body)
	if err != nil {
		return GenerateResult{}, err
	}
	defer stream.Close()

	var text strings.Builder
	out := GenerateResult{ModelIdentifier: req.ModelIdentifier}
	serr := scanSSEData(stream, func(payload []byte) error {
		var frame struct {
			Model   string `json:"model"`
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
			Usage *struct {
				PromptTokens     int `json:"prompt_tokens"`
				CompletionTokens int `json:"completion_tokens"`
			} `json:"usage"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(payload, &frame); err != nil {
			return nil
		}
		if frame.Error != nil {
			return fmt.Errorf("modeladapter: openai stream error: %s", frame.Error.Message)
		}
		if frame.Model != "" {
			out.ModelIdentifier = frame.Model
		}
		if frame.Usage != nil {
			out.Usage.InputTokens = frame.Usage.PromptTokens
			out.Usage.OutputTokens = frame.Usage.CompletionTokens
		}
		for _, ch := range frame.Choices {
			if ch.Delta.Content == "" {
				continue
			}
			text.WriteString(ch.Delta.Content)
			if err := onDelta(ch.Delta.Content); err != nil {
				return err
			}
		}
		return nil
	})
	out.Text = text.String()
	if serr != nil {
		return out, serr
	}
	return out, nil
}

// The self-hosted adapter deliberately does NOT implement StreamingAdapter: the
// Python runtime exposes /generate, not a streaming endpoint, and claiming a
// capability the runtime lacks would turn every self-hosted stream into a
// provider error. It degrades to one delta until that endpoint exists.
