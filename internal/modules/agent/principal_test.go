package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/aiforge/aiforge/internal/modules/agenttool"
	"github.com/aiforge/aiforge/internal/modules/modeladapter"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// recordingAdapter captures every prompt actually sent to the model, so the D6
// claim ("the model can never read the principal") is asserted against the real
// wire payload rather than against our intentions.
type recordingAdapter struct {
	replies []string
	calls   int
	systems []string
	prompts []string
}

func (a *recordingAdapter) Provider() modeladapter.Provider { return "test" }

func (a *recordingAdapter) Generate(_ context.Context, req modeladapter.GenerateRequest) (modeladapter.GenerateResult, error) {
	a.systems = append(a.systems, req.System)
	a.prompts = append(a.prompts, req.Prompt)
	i := a.calls
	a.calls++
	reply := a.replies[len(a.replies)-1]
	if i < len(a.replies) {
		reply = a.replies[i]
	}
	return modeladapter.GenerateResult{ModelIdentifier: "test-model-1", Text: reply,
		Usage: modeladapter.TokenUsage{InputTokens: 10, OutputTokens: 5}}, nil
}

func (a *recordingAdapter) Embed(context.Context, modeladapter.EmbedRequest) (modeladapter.EmbedResult, error) {
	return modeladapter.EmbedResult{}, domerr.New(domerr.CodeInternal, "not used")
}

// The secret the product passes; if it ever appears in a prompt, the isolation
// story of D6 is broken.
const secretTenant = "tenant-should-never-be-visible-to-the-model"

func TestPrincipalNeverReachesTheModel(t *testing.T) {
	adapter := &recordingAdapter{replies: []string{
		`{"action":"tool_call","tool":"get_order_status","args":{"order_id":1}}`,
		`{"action":"finalize","outputs":{"amount":1,"summary":"ok"}}`,
	}}
	disp := &fakeDispatcher{outcomes: map[string]agenttool.DispatchOutcome{
		"get_order_status": {Class: agenttool.OutcomeOK, Output: map[string]any{"status": "in_transit"}},
	}}
	env := newTestEnv(t, adapter, disp)

	run, err := env.svc.TriggerSync(context.Background(), TriggerInput{
		CapabilityID: env.caps.ID,
		Goal:         map[string]any{"objective": "where is my order"},
		Principal:    map[string]any{"tenant_id": secretTenant, "user_id": "u_991"},
	})
	if err != nil {
		t.Fatalf("TriggerSync: %v", err)
	}
	if run.Status != RunSucceeded {
		t.Fatalf("want succeeded, got %s (%s)", run.Status, run.Error)
	}
	if run.Principal["tenant_id"] != secretTenant {
		t.Fatalf("the run did not keep the principal: %+v", run.Principal)
	}

	if len(adapter.prompts) == 0 {
		t.Fatal("the model was never called; the assertion below would be vacuous")
	}
	for i, p := range adapter.prompts {
		if strings.Contains(p, secretTenant) {
			t.Fatalf("prompt %d leaked the principal:\n%s", i, p)
		}
	}
	for i, s := range adapter.systems {
		if strings.Contains(s, secretTenant) {
			t.Fatalf("system prompt %d leaked the principal:\n%s", i, s)
		}
	}
}

func TestPrincipalReachesEveryToolDispatch(t *testing.T) {
	adapter := &recordingAdapter{replies: []string{
		`{"action":"tool_call","tool":"get_order_status","args":{"order_id":1}}`,
		`{"action":"tool_call","tool":"get_order_status","args":{"order_id":2}}`,
		`{"action":"finalize","outputs":{"amount":1,"summary":"ok"}}`,
	}}
	disp := &fakeDispatcher{outcomes: map[string]agenttool.DispatchOutcome{
		"get_order_status": {Class: agenttool.OutcomeOK, Output: map[string]any{"status": "in_transit"}},
	}}
	env := newTestEnv(t, adapter, disp)

	run, err := env.svc.TriggerSync(context.Background(), TriggerInput{
		CapabilityID: env.caps.ID,
		Goal:         map[string]any{"objective": "where are my orders"},
		Principal:    map[string]any{"tenant_id": secretTenant},
	})
	if err != nil {
		t.Fatalf("TriggerSync: %v", err)
	}
	if run.Status != RunSucceeded {
		t.Fatalf("want succeeded, got %s (%s)", run.Status, run.Error)
	}
	if len(disp.requests) < 2 {
		t.Fatalf("want at least 2 dispatches, got %d", len(disp.requests))
	}
	for i, req := range disp.requests {
		if req.Principal["tenant_id"] != secretTenant {
			t.Fatalf("dispatch %d lost the principal: %+v", i, req.Principal)
		}
		if req.RunID == nil || *req.RunID != run.ID {
			t.Fatalf("dispatch %d did not carry the run id", i)
		}
	}
}

// A run started without a principal must behave exactly as before — the whole
// feature is additive.
func TestRunWithoutPrincipalIsUnchanged(t *testing.T) {
	adapter := &recordingAdapter{replies: []string{`{"action":"finalize","outputs":{"amount":1,"summary":"ok"}}`}}
	env := newTestEnv(t, adapter, &fakeDispatcher{})

	run := env.run(t, map[string]any{"objective": "hello"})
	if run.Status != RunSucceeded {
		t.Fatalf("want succeeded, got %s (%s)", run.Status, run.Error)
	}
	if run.Principal != nil {
		t.Fatalf("a run with no principal should store none, got %+v", run.Principal)
	}
}
