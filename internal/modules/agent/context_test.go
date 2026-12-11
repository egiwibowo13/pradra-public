package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/agenttool"
)

// routedTool builds a granted tool with routing metadata.
func routedTool(name string, kw ...string) *agenttool.Tool {
	return &agenttool.Tool{ID: uuid.New(), Name: name, SideEffect: agenttool.ReadOnly,
		Routing: agenttool.Routing{Keywords: kw}}
}

// finalizeOnce is a model that finalizes immediately, so a test can inspect the
// prompt it was given without driving a whole loop.
func finalizeOnce() *scriptedAdapter {
	return &scriptedAdapter{replies: []string{
		`{"action":"finalize","outputs":{"amount":1,"summary":"done"}}`,
	}}
}

// The manifest is paid for on every turn, so the model must see the budgeted
// subset — and the tools it sees must be the ones the question is about.
func TestLoopOffersOnlyTheSelectedTools(t *testing.T) {
	// Two tools are clearly about the question and three are clearly not; two
	// more ALSO match, so the budget has to cut something that scored.
	disp := &fakeDispatcher{tools: []*agenttool.Tool{
		routedTool("refund_order", "refund"),
		routedTool("refund_history", "refund"),
		routedTool("refund_policy", "refund"),
		routedTool("payroll_report", "payroll"),
		routedTool("hvac_status", "hvac"),
		routedTool("ticket_create", "ticket"),
	}}
	adapter := finalizeOnce()
	env := newTestEnv(t, adapter, disp)
	if _, err := env.repo.UpsertConfig(context.Background(), UpsertConfigInput{
		CapabilityID: env.caps.ID, MaxSteps: 4, MaxWallTimeSeconds: 60,
		ApprovalTTLSeconds: 3600, MaxToolsPerTurn: 2,
	}); err != nil {
		t.Fatalf("config: %v", err)
	}

	run, err := env.svc.TriggerSync(context.Background(), TriggerInput{
		CapabilityID: env.caps.ID, Goal: map[string]any{"objective": "please refund this"},
	})
	if err != nil || run.Status != RunSucceeded {
		t.Fatalf("run status = %s (%s) err=%v", run.Status, run.Error, err)
	}
	system := adapter.lastSystem
	if !strings.Contains(system, "refund_order") {
		t.Errorf("the relevant tool was not offered:\n%s", system)
	}
	// The budget really cut: only two of the three matching tools survive, and
	// nothing unrelated does.
	offered := 0
	for _, name := range []string{"refund_order", "refund_history", "refund_policy"} {
		if strings.Contains(system, name) {
			offered++
		}
	}
	if offered != 2 {
		t.Errorf("budget of 2 offered %d matching tools:\n%s", offered, system)
	}
	for _, unwanted := range []string{"payroll_report", "hvac_status", "ticket_create"} {
		if strings.Contains(system, unwanted) {
			t.Errorf("an unrelated tool reached the model: %s", unwanted)
		}
	}
}

// Acceptance criterion: the system prompt prefix must be byte-identical between
// turns, or provider-side prompt caching stops paying for itself.
func TestSystemPromptIsIdenticalAcrossTurns(t *testing.T) {
	disp := &fakeDispatcher{tools: []*agenttool.Tool{routedTool("count", "count")}}
	disp.outcomes = map[string]agenttool.DispatchOutcome{
		"count": {Class: agenttool.OutcomeOK, Tool: disp.tools[0], Output: map[string]any{"amount": 1.0}},
	}
	adapter := &scriptedAdapter{replies: []string{
		`{"action":"plan","plan":"first"}`,
		`{"action":"tool_call","tool":"count","args":{}}`,
		`{"action":"finalize","outputs":{"amount":1,"summary":"done"}}`,
	}}
	env := newTestEnv(t, adapter, disp)

	run := env.run(t, map[string]any{"objective": "count the widgets"})
	if run.Status != RunSucceeded {
		t.Fatalf("run status = %s (%s)", run.Status, run.Error)
	}
	if len(adapter.systems) < 3 {
		t.Fatalf("expected at least 3 turns, got %d", len(adapter.systems))
	}
	for i, s := range adapter.systems {
		if s != adapter.systems[0] {
			t.Fatalf("system prompt changed on turn %d; prompt caching would stop applying", i+1)
		}
	}
}

// The digest rides at the very END of the USER prompt: it is the freshest thing
// the model reads, and it must never enter the system prompt, which is
// instructions.
func TestAppContextDigestGoesLastInTheUserPrompt(t *testing.T) {
	disp := &fakeDispatcher{
		tools: []*agenttool.Tool{routedTool("refund_order", "refund")},
		grounding: agenttool.Grounding{
			Block:  "<current-context type=\"order_detail\">\nStatus: shipped\n</current-context>",
			Pinned: []string{"refund_order"},
		},
	}
	adapter := finalizeOnce()
	env := newTestEnv(t, adapter, disp)

	run, err := env.svc.TriggerSync(context.Background(), TriggerInput{
		CapabilityID: env.caps.ID,
		Goal:         map[string]any{"objective": "why is it late"},
		AppContext:   &agenttool.AppContext{Type: "order_detail", ID: "12345"},
	})
	if err != nil || run.Status != RunSucceeded {
		t.Fatalf("run status = %s (%s) err=%v", run.Status, run.Error, err)
	}
	if len(disp.grounded) != 1 {
		t.Fatalf("expected one grounding call, got %d", len(disp.grounded))
	}
	if disp.grounded[0].Context.ID != "12345" {
		t.Errorf("the context did not reach grounding: %+v", disp.grounded[0].Context)
	}
	prompt := adapter.lastPrompt
	idx := strings.Index(prompt, "current-context")
	if idx < 0 {
		t.Fatalf("digest missing from the user prompt:\n%s", prompt)
	}
	if strings.Index(prompt, "GOAL (data)") > idx {
		t.Error("the digest must come after the goal and the trace, not before")
	}
	if !strings.HasSuffix(strings.TrimSpace(prompt), "Next action:") {
		t.Error("the digest must sit immediately before the next-action instruction")
	}
	if strings.Contains(adapter.lastSystem, "current-context") {
		t.Error("the digest leaked into the system prompt, which is instructions")
	}
	// Recorded on the run, so a resume after an approval re-grounds on the same
	// record and the trace shows which screen the question came from.
	if run.AppContext == nil || run.AppContext.ID != "12345" {
		t.Errorf("app context was not recorded on the run: %+v", run.AppContext)
	}
}

// A run with no app context is byte-identical to a pre-P-206 run: no grounding
// call, nothing added to the prompt.
func TestNoAppContextChangesNothing(t *testing.T) {
	disp := &fakeDispatcher{tools: []*agenttool.Tool{routedTool("count", "count")}}
	adapter := finalizeOnce()
	env := newTestEnv(t, adapter, disp)

	run := env.run(t, map[string]any{"objective": "count the widgets"})
	if run.Status != RunSucceeded {
		t.Fatalf("run status = %s (%s)", run.Status, run.Error)
	}
	if len(disp.grounded) != 0 {
		t.Error("grounding ran for a run that carried no app context")
	}
	if strings.Contains(adapter.lastPrompt, "current-context") {
		t.Error("an ungrounded run gained a context block")
	}
}

// Grounding pins tools into the selector budget: on an order page the order
// tools are offered whatever the wording of the question.
func TestPinnedToolsSurviveTheBudget(t *testing.T) {
	pinned := routedTool("refund_order") // no keywords at all
	disp := &fakeDispatcher{
		tools: []*agenttool.Tool{
			routedTool("payroll_report", "payroll"),
			routedTool("hvac_status", "hvac"),
			pinned,
		},
		grounding: agenttool.Grounding{Pinned: []string{"refund_order"}},
	}
	adapter := finalizeOnce()
	env := newTestEnv(t, adapter, disp)
	if _, err := env.repo.UpsertConfig(context.Background(), UpsertConfigInput{
		CapabilityID: env.caps.ID, MaxSteps: 4, MaxWallTimeSeconds: 60,
		ApprovalTTLSeconds: 3600, MaxToolsPerTurn: 1,
	}); err != nil {
		t.Fatalf("config: %v", err)
	}

	if _, err := env.svc.TriggerSync(context.Background(), TriggerInput{
		CapabilityID: env.caps.ID,
		Goal:         map[string]any{"objective": "what about this one"},
		AppContext:   &agenttool.AppContext{Type: "order_detail", ID: "1"},
	}); err != nil {
		t.Fatalf("TriggerSync: %v", err)
	}
	if !strings.Contains(adapter.lastSystem, "refund_order") {
		t.Errorf("the pinned tool lost its guaranteed slot:\n%s", adapter.lastSystem)
	}
}

// A tool that was not offered is still callable by name: the selector decides
// what is ADVERTISED, never what may run. Being unlisted is an omission, not a
// permission.
func TestUnofferedToolStillDispatches(t *testing.T) {
	hidden := routedTool("payroll_report", "payroll")
	disp := &fakeDispatcher{
		tools: []*agenttool.Tool{routedTool("refund_order", "refund"), hidden},
		outcomes: map[string]agenttool.DispatchOutcome{
			"payroll_report": {Class: agenttool.OutcomeOK, Tool: hidden, Output: map[string]any{"amount": 3.0}},
		},
	}
	adapter := &scriptedAdapter{replies: []string{
		`{"action":"tool_call","tool":"payroll_report","args":{}}`,
		`{"action":"finalize","outputs":{"amount":3,"summary":"done"}}`,
	}}
	env := newTestEnv(t, adapter, disp)
	if _, err := env.repo.UpsertConfig(context.Background(), UpsertConfigInput{
		CapabilityID: env.caps.ID, MaxSteps: 4, MaxWallTimeSeconds: 60,
		ApprovalTTLSeconds: 3600, MaxToolsPerTurn: 1,
	}); err != nil {
		t.Fatalf("config: %v", err)
	}

	run, err := env.svc.TriggerSync(context.Background(), TriggerInput{
		CapabilityID: env.caps.ID, Goal: map[string]any{"objective": "refund please"},
	})
	if err != nil || run.Status != RunSucceeded {
		t.Fatalf("run status = %s (%s) err=%v", run.Status, run.Error, err)
	}
	if len(disp.requests) != 1 || disp.requests[0].ToolName != "payroll_report" {
		t.Fatalf("the unoffered tool was not dispatched: %+v", disp.requests)
	}
}
