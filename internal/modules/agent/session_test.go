package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/agenttool"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// fakeConversation is a Conversation that serves a fixed replay block, a fixed
// session principal, and records the turn written back.
type fakeConversation struct {
	block     string
	principal map[string]any
	err       error

	contextCalls int
	turns        []conversationTurn
	recordErr    error
}

type conversationTurn struct {
	sessionID   uuid.UUID
	user, asst  string
	toolNames   []string
	toolOutputs []map[string]any
	runID       uuid.UUID
}

func (c *fakeConversation) SessionContext(_ context.Context, _, _ uuid.UUID) (string, error) {
	c.contextCalls++
	if c.err != nil {
		return "", c.err
	}
	return c.block, nil
}

func (c *fakeConversation) SessionPrincipal(_ context.Context, _, _ uuid.UUID) (map[string]any, error) {
	if c.err != nil {
		return nil, c.err
	}
	return c.principal, nil
}

func (c *fakeConversation) RecordTurn(_ context.Context, sessionID uuid.UUID,
	user, asst string, toolNames []string, toolOutputs []map[string]any,
	_, _ int, _ float64, runID uuid.UUID) error {
	c.turns = append(c.turns, conversationTurn{sessionID, user, asst, toolNames, toolOutputs, runID})
	return c.recordErr
}

// TestRunWithoutSessionIsUnchanged is the P-200 D5 regression test for the agent
// loop: wiring the session layer must not change a session-less run at all.
func TestRunWithoutSessionIsUnchanged(t *testing.T) {
	adapter := &recordingAdapter{replies: []string{`{"action":"finalize","outputs":{"amount":1,"summary":"ok"}}`}}
	env := newTestEnv(t, adapter, &fakeDispatcher{})
	convo := &fakeConversation{block: "SHOULD NOT APPEAR"}
	env.svc.SetConversation(convo)

	run := env.run(t, map[string]any{"objective": "hello"})
	if run.Status != RunSucceeded {
		t.Fatalf("want succeeded, got %s (%s)", run.Status, run.Error)
	}
	if run.SessionID != nil {
		t.Fatalf("a session-less run stored a session id: %v", run.SessionID)
	}
	if convo.contextCalls != 0 {
		t.Fatalf("the session layer was consulted %d times on a session-less run", convo.contextCalls)
	}
	if len(convo.turns) != 0 {
		t.Fatalf("a session-less run wrote %d transcript turns", len(convo.turns))
	}
	for i, p := range adapter.prompts {
		if strings.Contains(p, "SHOULD NOT APPEAR") {
			t.Fatalf("prompt %d gained conversation history on a session-less run:\n%s", i, p)
		}
	}
}

func TestSessionRunInheritsThePrincipal(t *testing.T) {
	// D6 across a conversation: the run takes the session's stamped principal and
	// forwards it to every tool dispatch, without the caller resupplying it.
	adapter := &recordingAdapter{replies: []string{
		`{"action":"tool_call","tool":"get_order_status","args":{"order_id":1}}`,
		`{"action":"finalize","outputs":{"amount":1,"summary":"ok"}}`,
	}}
	disp := &fakeDispatcher{outcomes: map[string]agenttool.DispatchOutcome{
		"get_order_status": {Class: agenttool.OutcomeOK, Output: map[string]any{"status": "in_transit"}},
	}}
	env := newTestEnv(t, adapter, disp)
	convo := &fakeConversation{principal: map[string]any{"tenant_id": secretTenant}}
	env.svc.SetConversation(convo)
	sessionID := uuid.New()

	run, err := env.svc.TriggerSync(context.Background(), TriggerInput{
		CapabilityID: env.caps.ID,
		Goal:         map[string]any{"objective": "where is my order"},
		SessionID:    &sessionID,
	})
	if err != nil {
		t.Fatalf("TriggerSync: %v", err)
	}
	if run.Status != RunSucceeded {
		t.Fatalf("want succeeded, got %s (%s)", run.Status, run.Error)
	}
	if run.Principal["tenant_id"] != secretTenant {
		t.Fatalf("the run did not inherit the session principal: %+v", run.Principal)
	}
	if len(disp.requests) == 0 {
		t.Fatal("no dispatch happened; the assertion below would be vacuous")
	}
	for i, req := range disp.requests {
		if req.Principal["tenant_id"] != secretTenant {
			t.Fatalf("dispatch %d did not inherit the session principal: %+v", i, req.Principal)
		}
	}
	// And it still never reaches the model.
	for i, p := range adapter.prompts {
		if strings.Contains(p, secretTenant) {
			t.Fatalf("prompt %d leaked the inherited principal:\n%s", i, p)
		}
	}
}

func TestSessionRunRefusesAPerRunPrincipal(t *testing.T) {
	// The explicit negative test: if a per-turn principal were accepted, one
	// request in the middle of a conversation could re-point the agent — and every
	// tool handler it calls — at another customer's data, and nothing in the
	// transcript would show it happened. Refused, not merged, not ignored.
	adapter := &recordingAdapter{replies: []string{`{"action":"finalize","outputs":{"amount":1,"summary":"ok"}}`}}
	env := newTestEnv(t, adapter, &fakeDispatcher{})
	env.svc.SetConversation(&fakeConversation{principal: map[string]any{"tenant_id": "store-a"}})
	sessionID := uuid.New()

	_, err := env.svc.TriggerSync(context.Background(), TriggerInput{
		CapabilityID: env.caps.ID,
		Goal:         map[string]any{"objective": "hello"},
		SessionID:    &sessionID,
		Principal:    map[string]any{"tenant_id": "store-b"},
	})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeInvalidInput {
		t.Fatalf("want a refusal when a principal is supplied alongside a session, got %v", err)
	}
	if adapter.calls != 0 {
		t.Fatal("the loop ran despite the refused principal")
	}
}

func TestSessionRunReplaysHistoryAndRecordsTheTurn(t *testing.T) {
	adapter := &recordingAdapter{replies: []string{
		`{"action":"tool_call","tool":"get_order_status","args":{"order_id":1}}`,
		`{"action":"finalize","outputs":{"amount":3,"summary":"three open orders"}}`,
	}}
	disp := &fakeDispatcher{outcomes: map[string]agenttool.DispatchOutcome{
		"get_order_status": {Class: agenttool.OutcomeOK, Output: map[string]any{"amount": 3, "status": "open"}},
	}}
	env := newTestEnv(t, adapter, disp)
	convo := &fakeConversation{block: "CONVERSATION SO FAR (data)\nUSER: what did I order?"}
	env.svc.SetConversation(convo)
	sessionID := uuid.New()

	run, err := env.svc.TriggerSync(context.Background(), TriggerInput{
		CapabilityID: env.caps.ID,
		Goal:         map[string]any{"objective": "how many are open"},
		SessionID:    &sessionID,
	})
	if err != nil {
		t.Fatalf("TriggerSync: %v", err)
	}
	if run.Status != RunSucceeded {
		t.Fatalf("want succeeded, got %s (%s)", run.Status, run.Error)
	}

	// The replay reaches the model, and it reaches it in the USER prompt (data),
	// never in the system prompt (trusted instructions).
	if len(adapter.prompts) == 0 || !strings.Contains(adapter.prompts[0], "what did I order?") {
		t.Fatalf("history did not reach the model:\n%v", adapter.prompts)
	}
	for i, s := range adapter.systems {
		if strings.Contains(s, "what did I order?") {
			t.Fatalf("history leaked into system prompt %d — it is data, not instructions", i)
		}
	}
	// The conversation block precedes the goal, so the long static system prefix
	// stays byte-identical between turns (prompt caching).
	if strings.Index(adapter.prompts[0], "CONVERSATION SO FAR") > strings.Index(adapter.prompts[0], "GOAL (data)") {
		t.Fatal("the conversation block must precede the goal in the user prompt")
	}

	if len(convo.turns) != 1 {
		t.Fatalf("expected exactly one recorded turn, got %d", len(convo.turns))
	}
	turn := convo.turns[0]
	if turn.sessionID != sessionID {
		t.Fatalf("turn recorded against the wrong session: %v", turn.sessionID)
	}
	if turn.runID != run.ID {
		t.Fatalf("turn did not correlate back to its run: %v", turn.runID)
	}
	// The tool result rides the turn as digest material — that is what lets a
	// follow-up ask about data that never appeared in the prose answer.
	if len(turn.toolNames) == 0 || turn.toolNames[0] != "get_order_status" {
		t.Fatalf("tool results not carried into the digest: %v", turn.toolNames)
	}
	if len(turn.toolOutputs) != len(turn.toolNames) {
		t.Fatalf("tool names and outputs must stay parallel: %d vs %d", len(turn.toolNames), len(turn.toolOutputs))
	}
}

func TestFailedSessionRunRecordsNoTurn(t *testing.T) {
	// A failed run has no answer to remember, and writing its error as an
	// assistant message would teach the conversation that the error was the answer.
	adapter := &recordingAdapter{replies: []string{`not json at all`}}
	env := newTestEnv(t, adapter, &fakeDispatcher{})
	convo := &fakeConversation{}
	env.svc.SetConversation(convo)
	sessionID := uuid.New()

	run, err := env.svc.TriggerSync(context.Background(), TriggerInput{
		CapabilityID: env.caps.ID,
		Goal:         map[string]any{"objective": "hello"},
		SessionID:    &sessionID,
	})
	if err != nil {
		t.Fatalf("TriggerSync: %v", err)
	}
	if run.Status == RunSucceeded {
		t.Fatal("expected the run to exhaust its step budget on unparseable replies")
	}
	if len(convo.turns) != 0 {
		t.Fatalf("a failed run wrote %d transcript turns", len(convo.turns))
	}
}

func TestSessionRunFailsWhenHistoryCannotBeLoaded(t *testing.T) {
	// Looping without memory here would look like a bad agent, and the caller
	// cannot tell the difference — so the run fails instead.
	adapter := &recordingAdapter{replies: []string{`{"action":"finalize","outputs":{"amount":1,"summary":"ok"}}`}}
	env := newTestEnv(t, adapter, &fakeDispatcher{})
	env.svc.SetConversation(&fakeConversation{err: domerr.New(domerr.CodeNotFound, "session not found")})
	sessionID := uuid.New()

	_, err := env.svc.TriggerSync(context.Background(), TriggerInput{
		CapabilityID: env.caps.ID,
		Goal:         map[string]any{"objective": "hello"},
		SessionID:    &sessionID,
	})
	// The session lookup happens at createRun (for the principal), so the refusal
	// surfaces before a run row is even written.
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("want NOT_FOUND surfaced, got %v", err)
	}
	if adapter.calls != 0 {
		t.Fatal("the loop ran despite an unresolvable session")
	}
}

func TestSessionRunSucceedsWhenTheTranscriptWriteFails(t *testing.T) {
	// The run already succeeded and its trace is durable; failing it here would
	// discard completed (possibly side-effecting) work over a transcript write.
	adapter := &recordingAdapter{replies: []string{`{"action":"finalize","outputs":{"amount":1,"summary":"ok"}}`}}
	env := newTestEnv(t, adapter, &fakeDispatcher{})
	env.svc.SetConversation(&fakeConversation{recordErr: domerr.New(domerr.CodeInternal, "db down")})
	sessionID := uuid.New()

	run, err := env.svc.TriggerSync(context.Background(), TriggerInput{
		CapabilityID: env.caps.ID,
		Goal:         map[string]any{"objective": "hello"},
		SessionID:    &sessionID,
	})
	if err != nil {
		t.Fatalf("TriggerSync: %v", err)
	}
	if run.Status != RunSucceeded {
		t.Fatalf("a transcript write failure must not fail the run, got %s (%s)", run.Status, run.Error)
	}
}
