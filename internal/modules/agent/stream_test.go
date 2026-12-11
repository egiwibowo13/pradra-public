package agent

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/agenttool"
)

// captureEmitter records the event sequence a streaming client would have seen.
type captureEmitter struct {
	events []string
	deltas []string
	args   map[string]any
	stepID uuid.UUID
}

func (e *captureEmitter) State(phase string) { e.events = append(e.events, "state:"+phase) }
func (e *captureEmitter) ToolCall(tool string) {
	e.events = append(e.events, "tool_call:"+tool)
}

func (e *captureEmitter) ToolResult(tool string, isError bool, _ int64) {
	kind := "ok"
	if isError {
		kind = "error"
	}
	e.events = append(e.events, "tool_result:"+tool+":"+kind)
}

func (e *captureEmitter) ApprovalRequired(_, stepID uuid.UUID, tool string, args map[string]any) {
	e.events = append(e.events, "approval_required:"+tool)
	e.args = args
	e.stepID = stepID
}

func (e *captureEmitter) Delta(text string) {
	e.events = append(e.events, "delta")
	e.deltas = append(e.deltas, text)
}

func TestStreamedRunEmitsProgressAndTheAnswer(t *testing.T) {
	tool := &agenttool.Tool{ID: uuid.New(), Name: "count", SideEffect: agenttool.ReadOnly, CostWeight: 1}
	disp := &fakeDispatcher{
		tools: []*agenttool.Tool{tool},
		outcomes: map[string]agenttool.DispatchOutcome{
			"count": {Class: agenttool.OutcomeOK, Tool: tool, Output: map[string]any{"amount": 42.0}},
		},
	}
	adapter := &scriptedAdapter{replies: []string{
		`{"action":"tool_call","tool":"count","args":{}}`,
		`{"action":"finalize","outputs":{"amount":42,"summary":"42 widgets"}}`,
	}}
	env := newTestEnv(t, adapter, disp)

	em := &captureEmitter{}
	run, err := env.svc.TriggerStream(context.Background(), TriggerInput{
		CapabilityID: env.caps.ID, Goal: goal(),
	}, em)
	if err != nil {
		t.Fatalf("TriggerStream: %v", err)
	}
	if run.Status != RunSucceeded {
		t.Fatalf("run status = %s (%s)", run.Status, run.Error)
	}
	want := []string{
		"state:generating", "state:calling_tool", "tool_call:count", "tool_result:count:ok",
		"state:generating", "delta",
	}
	if len(em.events) != len(want) {
		t.Fatalf("events = %v, want %v", em.events, want)
	}
	for i := range want {
		if em.events[i] != want[i] {
			t.Fatalf("events = %v, want %v", em.events, want)
		}
	}
	// The trace is unchanged by being watched: a streamed run records the same
	// steps a background one does.
	if got := kinds(run.Steps); len(got) != 3 {
		t.Errorf("trace = %v, want tool_call + observation + finalize", got)
	}
	// A structured result is streamed whole, never reduced to one field.
	if len(em.deltas) != 1 || em.deltas[0] == "" {
		t.Errorf("deltas = %v", em.deltas)
	}
}

// A parked run tells the stream what is waiting and closes; it must not hold a
// socket open for however long a human takes to decide.
func TestStreamedRunReportsApprovalAndCloses(t *testing.T) {
	tool := &agenttool.Tool{ID: uuid.New(), Name: "create_order", SideEffect: agenttool.Consequential}
	disp := &fakeDispatcher{
		tools: []*agenttool.Tool{tool},
		outcomes: map[string]agenttool.DispatchOutcome{
			"create_order": {Class: agenttool.OutcomeApprovalRequired, Tool: tool,
				Message: "requires approval"},
		},
	}
	adapter := &scriptedAdapter{replies: []string{
		`{"action":"tool_call","tool":"create_order","args":{"sku":"A1"}}`,
	}}
	env := newTestEnv(t, adapter, disp)

	em := &captureEmitter{}
	run, err := env.svc.TriggerStream(context.Background(), TriggerInput{
		CapabilityID: env.caps.ID, Goal: goal(),
	}, em)
	if err != nil {
		t.Fatalf("TriggerStream: %v", err)
	}
	if run.Status != RunAwaitingApproval {
		t.Fatalf("run status = %s, want awaiting_approval", run.Status)
	}
	last := em.events[len(em.events)-1]
	if last != "approval_required:create_order" {
		t.Errorf("last event = %q, want the approval event", last)
	}
	// The approver must see exactly what will execute, and needs the step id to
	// act on it.
	if em.args["sku"] != "A1" {
		t.Errorf("parked args not reported: %v", em.args)
	}
	if em.stepID == (uuid.UUID{}) {
		t.Error("approval event carried no step id")
	}
	// A parked consequential call has NOT executed.
	if len(disp.requests) != 1 || disp.requests[0].ApprovedBy != nil {
		t.Error("the parked call must not have executed")
	}
}

// A client that hangs up does not cancel the run: the trace must not have a
// hole, and a write that already fired cannot be un-fired by closing a socket.
func TestStreamedRunSurvivesClientDisconnect(t *testing.T) {
	tool := &agenttool.Tool{ID: uuid.New(), Name: "count", SideEffect: agenttool.ReadOnly}
	disp := &fakeDispatcher{
		tools: []*agenttool.Tool{tool},
		outcomes: map[string]agenttool.DispatchOutcome{
			"count": {Class: agenttool.OutcomeOK, Tool: tool, Output: map[string]any{"amount": 7.0}},
		},
	}
	adapter := &scriptedAdapter{replies: []string{
		`{"action":"tool_call","tool":"count","args":{}}`,
		`{"action":"finalize","outputs":{"amount":7,"summary":"seven"}}`,
	}}
	env := newTestEnv(t, adapter, disp)

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // the client is already gone before the first turn

	em := &captureEmitter{}
	run, err := env.svc.TriggerStream(ctx, TriggerInput{
		CapabilityID: env.caps.ID, Goal: goal(),
	}, em)
	if err != nil {
		t.Fatalf("TriggerStream: %v", err)
	}
	if run.Status != RunSucceeded {
		t.Fatalf("a disconnected client killed the run: %s (%s)", run.Status, run.Error)
	}
	if len(run.Steps) == 0 {
		t.Error("the run left no trace")
	}
}

// The unwatched path is untouched: Execute drives the same loop with no emitter
// and the run is identical.
func TestUnwatchedRunIsUnchanged(t *testing.T) {
	adapter := &scriptedAdapter{replies: []string{
		`{"action":"finalize","outputs":{"amount":1,"summary":"one"}}`,
	}}
	env := newTestEnv(t, adapter, &fakeDispatcher{})
	run := env.run(t, goal())
	if run.Status != RunSucceeded {
		t.Fatalf("run status = %s (%s)", run.Status, run.Error)
	}
}
