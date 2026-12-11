package prediction

import (
	"context"
	stderrors "errors"
	"testing"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// capturingPredictor records the exact request it was handed so a test can
// assert what the session integration did (and did not) add to it.
type capturingPredictor struct {
	last PredictRequest
}

func (p *capturingPredictor) Predict(_ context.Context, req PredictRequest) (*PredictResponse, error) {
	p.last = req
	return &PredictResponse{
		CapabilityID: req.CapabilityID,
		Outputs:      map[string]any{"answer": "hello"},
		Usage:        TokenUsage{InputTokens: 7, OutputTokens: 3},
		CostUSD:      0.25,
	}, nil
}

// recordingConversation is a ConversationStore that hands back a fixed block and
// records the turn it was asked to write.
type recordingConversation struct {
	block string
	err   error

	contextCalls int
	turns        []recordedTurn
	recordErr    error
}

type recordedTurn struct {
	sessionID  uuid.UUID
	user, asst string
	inTok      int
	outTok     int
	cost       float64
}

func (c *recordingConversation) SessionContext(_ context.Context, _, _ uuid.UUID) (string, error) {
	c.contextCalls++
	if c.err != nil {
		return "", c.err
	}
	return c.block, nil
}

func (c *recordingConversation) RecordTurn(_ context.Context, sessionID uuid.UUID,
	user, asst string, inTok, outTok int, cost float64) error {
	c.turns = append(c.turns, recordedTurn{sessionID, user, asst, inTok, outTok, cost})
	return c.recordErr
}

// TestPredictWithoutSessionIsUnchanged is the P-200 D5 regression test: the
// stateless path must not gain a session lookup, a prompt addition, or a
// transcript write just because sessions now exist.
func TestPredictWithoutSessionIsUnchanged(t *testing.T) {
	pred := &capturingPredictor{}
	svc, capID := newSvc(t, pred)
	convo := &recordingConversation{block: "SHOULD NOT APPEAR"}
	svc.SetConversationStore(convo)

	resp, err := svc.Predict(context.Background(), capID, map[string]any{"age": 30.0}, nil)
	if err != nil {
		t.Fatalf("Predict: %v", err)
	}
	if resp.Outputs["answer"] != "hello" {
		t.Fatalf("envelope changed: %+v", resp)
	}
	if pred.last.SessionID != nil {
		t.Fatalf("a stateless call carried a session id: %v", pred.last.SessionID)
	}
	if pred.last.History != "" {
		t.Fatalf("a stateless call had history appended to its prompt: %q", pred.last.History)
	}
	if convo.contextCalls != 0 {
		t.Fatalf("the session layer was consulted %d times on a stateless call", convo.contextCalls)
	}
	if len(convo.turns) != 0 {
		t.Fatalf("a stateless call wrote %d transcript turns", len(convo.turns))
	}
}

func TestPredictInSessionInjectsHistoryAndRecordsTheTurn(t *testing.T) {
	pred := &capturingPredictor{}
	svc, capID := newSvc(t, pred)
	convo := &recordingConversation{block: "CONVERSATION SO FAR (data)\nUSER: earlier question"}
	svc.SetConversationStore(convo)
	sessionID := uuid.New()

	if _, err := svc.PredictInSession(context.Background(), capID,
		map[string]any{"age": 30.0}, nil, &sessionID); err != nil {
		t.Fatalf("PredictInSession: %v", err)
	}

	if pred.last.SessionID == nil || *pred.last.SessionID != sessionID {
		t.Fatalf("session id did not reach the predictor: %v", pred.last.SessionID)
	}
	if pred.last.History != convo.block {
		t.Fatalf("history not forwarded verbatim:\n got %q\nwant %q", pred.last.History, convo.block)
	}
	if len(convo.turns) != 1 {
		t.Fatalf("expected exactly one recorded turn, got %d", len(convo.turns))
	}
	turn := convo.turns[0]
	if turn.sessionID != sessionID {
		t.Fatalf("turn recorded against the wrong session: %v", turn.sessionID)
	}
	if turn.asst != "hello" {
		t.Fatalf("assistant content = %q, want the served answer", turn.asst)
	}
	// The turn's metered spend rides the transcript, so a session's cost is
	// auditable from the conversation itself.
	if turn.inTok != 7 || turn.outTok != 3 || turn.cost != 0.25 {
		t.Fatalf("turn spend not recorded: %+v", turn)
	}
}

func TestPredictInSessionFailsWhenHistoryCannotBeLoaded(t *testing.T) {
	// Serving statelessly here would look exactly like the model forgetting, and
	// the caller has no way to tell the difference — so the turn fails instead.
	pred := &capturingPredictor{}
	svc, capID := newSvc(t, pred)
	svc.SetConversationStore(&recordingConversation{err: domerr.New(domerr.CodeNotFound, "session not found")})
	sessionID := uuid.New()

	_, err := svc.PredictInSession(context.Background(), capID, map[string]any{"age": 30.0}, nil, &sessionID)
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("want the session error surfaced, got %v", err)
	}
	if pred.last.CapabilityID != (uuid.UUID{}) {
		t.Fatal("inference ran despite an unresolvable session")
	}
}

func TestPredictInSessionRefusedWhenSessionsAreNotWired(t *testing.T) {
	pred := &capturingPredictor{}
	svc, capID := newSvc(t, pred)
	sessionID := uuid.New()

	_, err := svc.PredictInSession(context.Background(), capID, map[string]any{"age": 30.0}, nil, &sessionID)
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeInvalidInput {
		t.Fatalf("want a clear refusal when sessions are not enabled, got %v", err)
	}
}

func TestPredictInSessionStillAnswersWhenTheTranscriptWriteFails(t *testing.T) {
	// The inference was already paid for. A 500 here would charge the caller for
	// an answer they never receive, and they would retry and pay again; the cost of
	// this choice is one turn missing from the conversation's memory.
	pred := &capturingPredictor{}
	svc, capID := newSvc(t, pred)
	svc.SetConversationStore(&recordingConversation{recordErr: stderrors.New("db down")})
	sessionID := uuid.New()

	resp, err := svc.PredictInSession(context.Background(), capID, map[string]any{"age": 30.0}, nil, &sessionID)
	if err != nil {
		t.Fatalf("a transcript write failure must not fail the served turn: %v", err)
	}
	if resp.Outputs["answer"] != "hello" {
		t.Fatalf("answer lost: %+v", resp)
	}
}

func TestConversationTextPrefersASingleStringField(t *testing.T) {
	// The common chat shape. Wrapping it in JSON would make the model read its own
	// past answers as data structures rather than as things it said.
	if got := conversationText(map[string]any{"message": "hi there"}); got != "hi there" {
		t.Fatalf("single string field = %q, want the bare string", got)
	}
	// Anything else is stored as compact JSON so nothing is lost.
	got := conversationText(map[string]any{"a": "x", "b": 2})
	if got == "x" || got == "" {
		t.Fatalf("multi-field turn lost data: %q", got)
	}
	if conversationText(nil) != "" {
		t.Fatal("nil fields should render as empty")
	}
}
