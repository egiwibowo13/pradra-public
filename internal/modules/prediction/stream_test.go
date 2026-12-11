package prediction

import (
	"context"
	stderrors "errors"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// chunkPredictor emits its canned chunks through the sink and returns their
// concatenation as the answer — the shape a real streaming predictor has, where
// the response is defined by what was already sent.
type chunkPredictor struct {
	chunks []string
	calls  int
}

func (p *chunkPredictor) Predict(_ context.Context, req PredictRequest) (*PredictResponse, error) {
	return &PredictResponse{CapabilityID: req.CapabilityID,
		Outputs: map[string]any{"answer": strings.Join(p.chunks, "")}}, nil
}

func (p *chunkPredictor) PredictStream(_ context.Context, req PredictRequest, sink StreamSink) (*PredictResponse, error) {
	p.calls++
	if err := sink.State("generating"); err != nil {
		return nil, err
	}
	var sent strings.Builder
	for _, c := range p.chunks {
		if err := sink.Delta(c); err != nil {
			return nil, err
		}
		sent.WriteString(c)
	}
	return &PredictResponse{
		CapabilityID: req.CapabilityID,
		Outputs:      map[string]any{"answer": sent.String()},
		Usage:        TokenUsage{InputTokens: 5, OutputTokens: 9},
		CostUSD:      0.02,
	}, nil
}

type collectSink struct {
	phases []string
	deltas []string
}

func (s *collectSink) State(phase string) error { s.phases = append(s.phases, phase); return nil }
func (s *collectSink) Delta(text string) error  { s.deltas = append(s.deltas, text); return nil }
func (s *collectSink) text() string             { return strings.Join(s.deltas, "") }

// The budget gate runs before the first byte on the streaming path too, and it
// is the SAME gate: prepare() is shared, so it cannot be enforced on one
// transport and forgotten on the other.
func TestStreamBudgetExhaustedSendsNoDelta(t *testing.T) {
	pred := &chunkPredictor{chunks: []string{"a", "b"}}
	guard := &fakeGuard{checkErr: domerr.New(domerr.CodeRateLimited, "budget exhausted")}
	svc, capID := newGenSvc(t, pred, guard)

	sink := &collectSink{}
	_, err := svc.PredictStreamInSession(context.Background(), capID, map[string]any{"q": "hi"}, nil, nil, sink)
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeRateLimited {
		t.Fatalf("expected a rate-limited error, got %v", err)
	}
	if len(sink.deltas) != 0 {
		t.Errorf("deltas were sent despite an exhausted budget: %v", sink.deltas)
	}
	if pred.calls != 0 {
		t.Error("the predictor ran despite an exhausted budget")
	}
}

// A contract violation is refused before the stream reaches a model, exactly as
// the JSON endpoint refuses it.
func TestStreamValidatesTheContract(t *testing.T) {
	pred := &chunkPredictor{chunks: []string{"a"}}
	svc, capID := newGenSvc(t, pred, nil)

	sink := &collectSink{}
	_, err := svc.PredictStreamInSession(context.Background(), capID, map[string]any{}, nil, nil, sink)
	var verr *ValidationError
	if !stderrors.As(err, &verr) {
		t.Fatalf("expected a validation error, got %v", err)
	}
	if pred.calls != 0 || len(sink.deltas) != 0 {
		t.Error("an invalid request reached the model")
	}
}

// The transcript stores the concatenation of the deltas the client received —
// not a separately assembled string that could differ from it.
func TestStreamRecordsWhatWasSentToTheSession(t *testing.T) {
	pred := &chunkPredictor{chunks: []string{"Hello ", "there", "!"}}
	svc, capID := newGenSvc(t, pred, nil)
	convo := &recordingConversation{}
	svc.SetConversationStore(convo)

	sid := uuid.New()
	sink := &collectSink{}
	resp, err := svc.PredictStreamInSession(context.Background(), capID,
		map[string]any{"q": "hi"}, nil, &sid, sink)
	if err != nil {
		t.Fatalf("PredictStreamInSession: %v", err)
	}
	if len(convo.turns) != 1 {
		t.Fatalf("expected one recorded turn, got %d", len(convo.turns))
	}
	if convo.turns[0].asst != sink.text() {
		t.Errorf("stored %q != sent %q", convo.turns[0].asst, sink.text())
	}
	if resp.Outputs["answer"] != sink.text() {
		t.Errorf("response %v != sent %q", resp.Outputs["answer"], sink.text())
	}
	if convo.contextCalls != 1 {
		t.Errorf("expected the replay block to be loaded once, got %d", convo.contextCalls)
	}
}

// Metered spend is booked from a streamed answer the same way as from a
// non-streamed one — otherwise streaming would be a budget bypass.
func TestStreamBooksSpend(t *testing.T) {
	pred := &chunkPredictor{chunks: []string{"x"}}
	guard := &fakeGuard{}
	svc, capID := newGenSvc(t, pred, guard)

	if _, err := svc.PredictStreamInSession(context.Background(), capID,
		map[string]any{"q": "hi"}, nil, nil, &collectSink{}); err != nil {
		t.Fatalf("PredictStreamInSession: %v", err)
	}
	if len(guard.recorded) != 1 || guard.recorded[0].cost != 0.02 {
		t.Errorf("streamed spend not booked: %+v", guard.recorded)
	}
}

// A predictor with no streaming support answers "unavailable" rather than
// silently serving a non-streamed body on a streaming endpoint.
func TestStreamRefusesNonStreamingPredictor(t *testing.T) {
	svc, capID := newGenSvc(t, &meteredPredictor{}, nil)
	_, err := svc.PredictStreamInSession(context.Background(), capID,
		map[string]any{"q": "hi"}, nil, nil, &collectSink{})
	if err == nil {
		t.Fatal("expected the streaming request to be refused")
	}
}

// The dispatcher refuses a classic ML capability outright: one score does not
// arrive gradually, and faking that would be a worse answer than "no".
func TestDispatchStreamRefusesClassicML(t *testing.T) {
	d := NewDispatchPredictor(&meteredPredictor{}, &chunkPredictor{})
	_, err := d.PredictStream(context.Background(), PredictRequest{
		Route: Route{Type: ai_capability.TypeClassification},
	}, &collectSink{})
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeInvalidInput {
		t.Fatalf("expected a refusal, got %v", err)
	}
}

// ── over the wire ────────────────────────────────────────────────────────────

func TestHTTPPredictStreamFrames(t *testing.T) {
	pred := &chunkPredictor{chunks: []string{"Hel", "lo"}}
	svc, capID := newGenSvc(t, pred, nil)
	h := newTestRouter(svc)

	rec := do(t, h, http.MethodPost, "/api/v1/predict/"+capID.String()+"/stream",
		map[string]any{"inputs": map[string]any{"q": "hi"}})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Errorf("Content-Type = %q", ct)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"event: state\ndata: {\"phase\":\"generating\"}",
		"event: delta\ndata: {\"text\":\"Hel\"}",
		"event: delta\ndata: {\"text\":\"lo\"}",
		"event: done",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("stream is missing %q\n---\n%s", want, body)
		}
	}
	// `done` closes the stream with the metered spend, so a client never has to
	// make a second call to learn what the answer cost.
	if !strings.Contains(body, `"output_tokens":9`) || !strings.Contains(body, `"cost_usd":0.02`) {
		t.Errorf("done event lost usage/cost:\n%s", body)
	}
}

// The acceptance case: an exhausted budget ends the stream with RATE_LIMITED
// and ZERO deltas — the gate must not be "already flowing, so let it finish".
func TestHTTPPredictStreamBudgetErrorBeforeAnyDelta(t *testing.T) {
	pred := &chunkPredictor{chunks: []string{"nope"}}
	guard := &fakeGuard{checkErr: domerr.New(domerr.CodeRateLimited, "monthly budget exhausted")}
	svc, capID := newGenSvc(t, pred, guard)
	h := newTestRouter(svc)

	rec := do(t, h, http.MethodPost, "/api/v1/predict/"+capID.String()+"/stream",
		map[string]any{"inputs": map[string]any{"q": "hi"}})
	body := rec.Body.String()
	if strings.Contains(body, "event: delta") {
		t.Errorf("a delta was sent despite an exhausted budget:\n%s", body)
	}
	if !strings.Contains(body, "event: error") || !strings.Contains(body, `"code":"RATE_LIMITED"`) {
		t.Errorf("expected a RATE_LIMITED error event, got:\n%s", body)
	}
}

// A malformed request is refused as an ordinary HTTP error, before the stream
// opens: a client should not have to parse an event stream to learn its body
// was wrong.
func TestHTTPPredictStreamRefusesBadBodyBeforeOpening(t *testing.T) {
	svc, capID := newGenSvc(t, &chunkPredictor{}, nil)
	h := newTestRouter(svc)

	rec := do(t, h, http.MethodPost, "/api/v1/predict/"+capID.String()+"/stream",
		map[string]any{"inputs": map[string]any{"q": "hi"}, "session_id": "not-a-uuid"})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "event:") {
		t.Error("the stream was opened for a malformed request")
	}
}

// The non-streaming path is unchanged by P-205: same envelope, same recording,
// no session lookup when no session was named (the P-204 regression, re-run
// after the prepare/complete refactor).
func TestNonStreamingPathUnchanged(t *testing.T) {
	pred := &capturingPredictor{}
	svc, capID := newGenSvc(t, pred, nil)
	convo := &recordingConversation{block: "SHOULD NOT BE USED"}
	svc.SetConversationStore(convo)

	resp, err := svc.Predict(context.Background(), capID, map[string]any{"q": "hi"}, nil)
	if err != nil {
		t.Fatalf("Predict: %v", err)
	}
	if resp.Outputs["answer"] != "hello" {
		t.Errorf("unexpected envelope: %v", resp.Outputs)
	}
	if convo.contextCalls != 0 || len(convo.turns) != 0 {
		t.Error("a session-less prediction touched the conversation store")
	}
	if pred.last.History != "" || pred.last.SessionID != nil {
		t.Error("a session-less prediction carried session state into the request")
	}
}
