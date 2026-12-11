package httpserver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

func TestSSEHeadersDefeatProxyBuffering(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/predict/x/stream", nil)
	sse, ok := NewSSE(rec, req)
	if !ok {
		t.Fatal("NewSSE refused a flushable recorder")
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/event-stream") {
		t.Errorf("Content-Type = %q", got)
	}
	// Without this header nginx buffers the whole response and every delta
	// arrives at once: correct code, no streaming.
	if got := rec.Header().Get("X-Accel-Buffering"); got != "no" {
		t.Errorf("X-Accel-Buffering = %q, want no", got)
	}
	if got := rec.Header().Get(StreamVersionHeader); got != StreamVersion {
		t.Errorf("%s = %q", StreamVersionHeader, got)
	}
	if err := sse.Send(EventDelta, DeltaEvent{Text: "hi"}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	want := "event: delta\ndata: {\"text\":\"hi\"}\n\n"
	if body := rec.Body.String(); body != want {
		t.Errorf("frame = %q, want %q", body, want)
	}
}

func TestSSEStopsWritingAfterDisconnect(t *testing.T) {
	rec := httptest.NewRecorder()
	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodPost, "/x", nil).WithContext(ctx)
	sse, ok := NewSSE(rec, req)
	if !ok {
		t.Fatal("NewSSE refused a flushable recorder")
	}
	cancel()
	if err := sse.Send(EventDelta, DeltaEvent{Text: "late"}); err == nil {
		t.Fatal("expected a send to a disconnected client to fail")
	}
	if !sse.Disconnected() {
		t.Error("Disconnected should report the hang-up")
	}
	if strings.Contains(rec.Body.String(), "late") {
		t.Error("wrote to a gone client")
	}
}

// A streamed failure must carry the same code the JSON envelope would, so a
// client handles both the same way. An exhausted budget is the case that
// matters: it has to read RATE_LIMITED, not INTERNAL.
func TestDomainErrorEventMatchesTheJSONCode(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/x", nil)
	ev := DomainErrorEvent(req, domerr.New(domerr.CodeRateLimited, "budget exhausted"))
	if ev.Code != string(CodeRateLimited) {
		t.Errorf("code = %q, want %q", ev.Code, CodeRateLimited)
	}
	if ev.Message == "" {
		t.Error("message must not be empty")
	}
}
