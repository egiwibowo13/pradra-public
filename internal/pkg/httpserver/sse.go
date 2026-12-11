package httpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Server-Sent Events transport for the streaming serving path (P-205).
//
// SSE, not WebSocket: the stream is one-way, and SSE rides ordinary HTTP, so
// the ingress, the Bearer/API-token auth middleware, rate limiting and audit
// that already exist apply to it with no special path. A WebSocket would demand
// its own proxy/timeout handling for a capability nothing here needs.

// StreamVersion is the version of the event contract (event names + payload
// shapes). It is sent as a response header so a client can refuse a stream it
// does not understand instead of silently mis-reading events.
const StreamVersion = "1"

// StreamVersionHeader carries StreamVersion on every SSE response.
const StreamVersionHeader = "X-Pradra-Stream-Version"

// DefaultKeepAlive is how often an idle stream emits a comment line. It exists
// to keep intermediaries from reaping a connection that is legitimately quiet —
// an agent waiting on a slow tool produces no events for a while.
const DefaultKeepAlive = 15 * time.Second

// SSE writes one Server-Sent Events response. Every write flushes: a buffered
// stream is indistinguishable from no stream at all.
//
// Writes are serialized by a mutex because the keep-alive ticker writes from its
// own goroutine; two interleaved event frames would be an unparseable stream.
type SSE struct {
	w   http.ResponseWriter
	f   http.Flusher
	ctx context.Context

	mu     sync.Mutex
	failed bool
}

// NewSSE writes the SSE response headers and returns the writer. It reports
// false (after writing a normal JSON error envelope) when the ResponseWriter
// cannot flush — without flushing there is no streaming, and silently degrading
// to a buffered response would look like a broken model rather than a broken
// transport.
//
// X-Accel-Buffering: no is the load-bearing header. nginx buffers proxied
// responses by default, which would hold every delta until the response ended:
// correct code, and the user still sees the whole answer appear at once. The
// header disables that per response, so it works even where the operator has not
// set proxy_buffering off.
func NewSSE(w http.ResponseWriter, r *http.Request) (*SSE, bool) {
	f, ok := w.(http.Flusher)
	if !ok {
		WriteError(w, r, http.StatusInternalServerError, CodeInternal,
			"streaming is not supported by this server configuration")
		return nil, false
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache, no-transform")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	h.Set(StreamVersionHeader, StreamVersion)
	w.WriteHeader(http.StatusOK)
	f.Flush()
	return &SSE{w: w, f: f, ctx: r.Context()}, true
}

// Send writes one named event carrying data as JSON.
//
// A send failure (client gone, broken pipe) is recorded and every later Send
// becomes a no-op returning the same error, so a caller that keeps working after
// a disconnect — an agent run finishing its trace — does not have to special-case
// every emit site.
func (s *SSE) Send(event string, data any) error {
	payload, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("sse: encode %s event: %w", event, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failed {
		return context.Canceled
	}
	if err := s.ctx.Err(); err != nil {
		s.failed = true
		return err
	}
	var b strings.Builder
	b.WriteString("event: ")
	b.WriteString(event)
	b.WriteString("\ndata: ")
	b.Write(payload)
	b.WriteString("\n\n")
	if _, err := s.w.Write([]byte(b.String())); err != nil {
		s.failed = true
		return err
	}
	s.f.Flush()
	return nil
}

// Comment writes an SSE comment line. Clients ignore it; intermediaries see
// traffic. Used by the keep-alive.
func (s *SSE) Comment(text string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failed || s.ctx.Err() != nil {
		return context.Canceled
	}
	if _, err := s.w.Write([]byte(": " + text + "\n\n")); err != nil {
		s.failed = true
		return err
	}
	s.f.Flush()
	return nil
}

// Done reports client disconnection: the request context is cancelled when the
// peer goes away, which is the only signal a server gets for a stream nobody is
// reading any more.
func (s *SSE) Done() <-chan struct{} { return s.ctx.Done() }

// Disconnected reports whether the client is gone or a write has already failed.
func (s *SSE) Disconnected() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.failed || s.ctx.Err() != nil
}

// KeepAlive emits a comment every interval until the returned stop is called or
// the client disconnects. Call stop before the handler returns.
func (s *SSE) KeepAlive(interval time.Duration) (stop func()) {
	if interval <= 0 {
		interval = DefaultKeepAlive
	}
	done := make(chan struct{})
	var once sync.Once
	go func() {
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-s.ctx.Done():
				return
			case <-t.C:
				if err := s.Comment("keep-alive"); err != nil {
					return
				}
			}
		}
	}()
	return func() { once.Do(func() { close(done) }) }
}

// ── the event contract (P-205) ───────────────────────────────────────────────
//
// Names are shared by the generative and the agent stream so one client parser
// reads both. A client that does not recognize an event must ignore it — new
// events are additive within a StreamVersion.

const (
	// EventState reports a phase change: retrieving | calling_tool | generating.
	EventState = "state"
	// EventToolCall names a tool about to be dispatched.
	EventToolCall = "tool_call"
	// EventToolResult reports that a dispatch finished. It deliberately carries
	// NO payload: a tool result can be large and can hold data that must not
	// reach the product's own end user. Knowing the call finished is enough.
	EventToolResult = "tool_result"
	// EventDelta is a chunk of answer text that has already passed the redactor.
	EventDelta = "delta"
	// EventApprovalRequired reports a run parked on a consequential tool call.
	EventApprovalRequired = "approval_required"
	// EventDone is the terminal success event: usage, cost, ids.
	EventDone = "done"
	// EventError is the terminal failure event, carrying the same code/message/
	// request_id triple as the JSON error envelope.
	EventError = "error"
)

// Stream phases carried by EventState.
const (
	PhaseRetrieving  = "retrieving"
	PhaseCallingTool = "calling_tool"
	PhaseGenerating  = "generating"
)

// StateEvent is the EventState payload.
type StateEvent struct {
	Phase string `json:"phase"`
}

// DeltaEvent is the EventDelta payload.
type DeltaEvent struct {
	Text string `json:"text"`
}

// ToolCallEvent is the EventToolCall payload.
type ToolCallEvent struct {
	Tool string `json:"tool"`
}

// ToolResultEvent is the EventToolResult payload — outcome shape only, never
// the tool's output.
type ToolResultEvent struct {
	Tool       string `json:"tool"`
	IsError    bool   `json:"is_error"`
	DurationMs int64  `json:"duration_ms"`
}

// ApprovalRequiredEvent is the EventApprovalRequired payload. Args are shown
// because the approver must see exactly what will execute — this is the same
// proposed call the approval queue renders, not a summary.
type ApprovalRequiredEvent struct {
	RunID  string         `json:"run_id"`
	StepID string         `json:"step_id"`
	Tool   string         `json:"tool"`
	Args   map[string]any `json:"args,omitempty"`
}

// DoneEvent is the EventDone payload. RunID is set by the agent stream,
// SessionID by a session-bound turn; Outputs carries the contract-shaped result
// so a client that only wants the final answer can ignore every delta.
type DoneEvent struct {
	CapabilityID string         `json:"capability_id,omitempty"`
	RunID        string         `json:"run_id,omitempty"`
	SessionID    string         `json:"session_id,omitempty"`
	Status       string         `json:"status,omitempty"`
	Outputs      map[string]any `json:"outputs,omitempty"`
	Usage        *StreamUsage   `json:"usage,omitempty"`
	CostUSD      float64        `json:"cost_usd"`
	// ContentFiltered reports that the answer was withheld or truncated by the
	// content filter (P-142), matching the non-streaming response marker.
	ContentFiltered bool `json:"content_filtered,omitempty"`
}

// StreamUsage is the metered token spend reported on EventDone.
type StreamUsage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

// ErrorEvent is the EventError payload: the JSON error envelope's body, so a
// client handles a streamed failure and a non-streamed one the same way.
type ErrorEvent struct {
	Code      string        `json:"code"`
	Message   string        `json:"message"`
	RequestID string        `json:"request_id"`
	Details   []ErrorDetail `json:"details,omitempty"`
}

// SendError writes a terminal error event mapped from a domain error, so the
// streamed code matches what the non-streaming endpoint would have returned
// (e.g. an exhausted budget is RATE_LIMITED on both paths).
func (s *SSE) SendError(r *http.Request, err error) {
	_ = s.Send(EventError, DomainErrorEvent(r, err))
}

// DomainErrorEvent maps a domain error to the streamed error payload.
func DomainErrorEvent(r *http.Request, err error) ErrorEvent {
	code, msg, details := describeError(err)
	return ErrorEvent{
		Code:      string(code),
		Message:   msg,
		RequestID: RequestIDFromContext(r.Context()),
		Details:   details,
	}
}
