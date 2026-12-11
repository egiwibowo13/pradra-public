package agenttool

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// fakeExternal records what crossed the seam and answers with a canned result.
type fakeExternal struct {
	calls []ExternalCall
	out   map[string]any
	err   error
}

func (f *fakeExternal) Invoke(_ context.Context, call ExternalCall) (map[string]any, error) {
	f.calls = append(f.calls, call)
	return f.out, f.err
}

// externalFixture registers one external tool with the given side-effect class
// and grants it to a capability.
func externalFixture(t *testing.T, class SideEffect) (*Service, *fakeExternal, uuid.UUID, uuid.UUID) {
	t.Helper()
	repo := newFakeRepo()
	svc := NewService(repo)
	orgID, capID, poolID := uuid.New(), uuid.New(), uuid.New()
	svc.SetWorkerPoolLookup(&fakePools{id: poolID, name: "acme"})
	ext := &fakeExternal{out: map[string]any{"status": "in_transit"}}
	svc.SetExternalInvoker(ext)

	tool, err := svc.Create(context.Background(), UpsertInput{
		OrgID: orgID, Name: "get_order_status", SideEffect: class,
		Backing:    BackingExternal,
		BackingRef: map[string]any{"transport": "worker", "pool": "acme"},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := repo.Grant(context.Background(), capID, tool.ID, nil); err != nil {
		t.Fatalf("grant: %v", err)
	}
	return svc, ext, orgID, capID
}

func TestExternalDispatchForwardsCallAndPrincipal(t *testing.T) {
	svc, ext, orgID, capID := externalFixture(t, ReadOnly)
	runID := uuid.New()

	out, err := svc.Dispatch(context.Background(), DispatchRequest{
		CapabilityID: capID, OrgID: orgID, ToolName: "get_order_status",
		Args:      map[string]any{"order_id": float64(12345)},
		Principal: map[string]any{"tenant_id": "store-a"},
		RunID:     &runID,
	})
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if out.Class != OutcomeOK {
		t.Fatalf("want OK, got %s: %s", out.Class, out.Message)
	}
	if out.Output["status"] != "in_transit" {
		t.Fatalf("result did not come back: %+v", out.Output)
	}
	if len(ext.calls) != 1 {
		t.Fatalf("want 1 invocation, got %d", len(ext.calls))
	}
	call := ext.calls[0]
	if call.Pool != "acme" || call.ToolName != "get_order_status" {
		t.Fatalf("wrong routing: %+v", call)
	}
	if call.Principal["tenant_id"] != "store-a" {
		t.Fatalf("principal did not reach the handler: %+v", call.Principal)
	}
	if call.RunID == nil || *call.RunID != runID {
		t.Fatal("run id did not reach the job")
	}
	if !call.Retryable {
		t.Fatal("a read_only call should be retryable")
	}
}

// A write tool must never be re-sent: Pradra cannot know whether the side
// effect already landed before a worker died.
func TestExternalWriteToolIsNotRetryable(t *testing.T) {
	svc, ext, orgID, capID := externalFixture(t, ReversibleWrite)
	if _, err := svc.Dispatch(context.Background(), DispatchRequest{
		CapabilityID: capID, OrgID: orgID, ToolName: "get_order_status",
		AllowReversibleWrite: true,
	}); err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if len(ext.calls) != 1 {
		t.Fatalf("want 1 invocation, got %d", len(ext.calls))
	}
	if ext.calls[0].Retryable {
		t.Fatal("a reversible_write call must not be marked retryable")
	}
}

// The side-effect gate runs BEFORE execution: a consequential external tool
// parks for approval without a job ever being enqueued.
func TestExternalConsequentialParksBeforeInvoking(t *testing.T) {
	svc, ext, orgID, capID := externalFixture(t, Consequential)
	out, err := svc.Dispatch(context.Background(), DispatchRequest{
		CapabilityID: capID, OrgID: orgID, ToolName: "get_order_status",
	})
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if out.Class != OutcomeApprovalRequired {
		t.Fatalf("want approval_required, got %s", out.Class)
	}
	if len(ext.calls) != 0 {
		t.Fatal("a consequential tool reached the worker before approval")
	}
}

// A worker that is not connected (or a handler that threw) is an OBSERVATION,
// never a crashed run — the loop must be able to keep going.
func TestExternalFailureIsAnOutcomeNotAnError(t *testing.T) {
	svc, ext, orgID, capID := externalFixture(t, ReadOnly)
	ext.err = errors.New("timed out waiting for a worker")

	out, err := svc.Dispatch(context.Background(), DispatchRequest{
		CapabilityID: capID, OrgID: orgID, ToolName: "get_order_status",
	})
	if err != nil {
		t.Fatalf("a backing failure must not be a Go error: %v", err)
	}
	if out.Class != OutcomeFailed {
		t.Fatalf("want failed, got %s", out.Class)
	}
	if out.Class.IsViolation() {
		t.Fatal("a worker outage is not a guardrail violation")
	}
}

// Args are still validated against the tool's schema before anything is
// enqueued — the external backing does not get a shortcut past step 2.
func TestExternalArgsStillValidated(t *testing.T) {
	repo := newFakeRepo()
	svc := NewService(repo)
	orgID, capID, poolID := uuid.New(), uuid.New(), uuid.New()
	svc.SetWorkerPoolLookup(&fakePools{id: poolID, name: "acme"})
	ext := &fakeExternal{out: map[string]any{}}
	svc.SetExternalInvoker(ext)

	tool, err := svc.Create(context.Background(), UpsertInput{
		OrgID: orgID, Name: "get_order_status", SideEffect: ReadOnly,
		InputSchema: map[string]any{"inputs": []any{
			map[string]any{"name": "order_id", "type": "integer", "required": true},
		}},
		Backing:    BackingExternal,
		BackingRef: map[string]any{"transport": "worker", "pool": "acme"},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := repo.Grant(context.Background(), capID, tool.ID, nil); err != nil {
		t.Fatalf("grant: %v", err)
	}

	out, err := svc.Dispatch(context.Background(), DispatchRequest{
		CapabilityID: capID, OrgID: orgID, ToolName: "get_order_status",
		Args: map[string]any{}, // missing the required field
	})
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if out.Class != OutcomeInvalidArgs {
		t.Fatalf("want invalid_args, got %s", out.Class)
	}
	if len(ext.calls) != 0 {
		t.Fatal("an invalid call reached the worker")
	}
}

// Configuration errors are caught at SAVE, not at dispatch: a tool that names a
// pool that does not exist can never look configured.
func TestExternalRefusesUnknownPoolAtSave(t *testing.T) {
	svc := NewService(newFakeRepo())
	svc.SetWorkerPoolLookup(&fakePools{id: uuid.New(), name: "acme"})
	_, err := svc.Create(context.Background(), UpsertInput{
		OrgID: uuid.New(), Name: "t", SideEffect: ReadOnly,
		Backing:    BackingExternal,
		BackingRef: map[string]any{"transport": "worker", "pool": "does-not-exist"},
	})
	if err == nil {
		t.Fatal("a tool naming an unknown pool was accepted")
	}
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("want NOT_FOUND, got %v", err)
	}
}

// Webhook is a declared-but-unbuilt transport (P-206). Accepting it would leave
// a tool that looks configured and can never run.
func TestExternalRefusesWebhookTransportForNow(t *testing.T) {
	svc := NewService(newFakeRepo())
	svc.SetWorkerPoolLookup(&fakePools{id: uuid.New(), name: "acme"})
	_, err := svc.Create(context.Background(), UpsertInput{
		OrgID: uuid.New(), Name: "t", SideEffect: ReadOnly,
		Backing:    BackingExternal,
		BackingRef: map[string]any{"transport": "webhook", "url": "https://example.com/hook"},
	})
	if err == nil {
		t.Fatal("webhook transport was accepted before it exists")
	}
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeInvalidInput {
		t.Fatalf("want VALIDATION_FAILED, got %v", err)
	}
}
