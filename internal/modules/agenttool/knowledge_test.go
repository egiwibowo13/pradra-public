package agenttool

import (
	"context"
	"testing"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// fakeDocs records the scope every knowledge_search dispatch was made with, so
// a test can assert the tool cannot search outside its configuration.
type fakeDocs struct {
	calls     int
	lastWS    uuid.UUID
	lastSrc   uuid.UUID
	lastVer   int
	lastQuery string
	lastMode  string
	err       error
}

func (f *fakeDocs) SearchDocuments(_ context.Context, ws, src uuid.UUID, version int, query, mode string) (map[string]any, error) {
	f.calls++
	f.lastWS, f.lastSrc, f.lastVer, f.lastQuery, f.lastMode = ws, src, version, query, mode
	if f.err != nil {
		return nil, f.err
	}
	return map[string]any{"document": "SOP", "results": []map[string]any{{"citation": "[SOP - Page 3]"}}}, nil
}

func knowledgeTool(name string, sourceID uuid.UUID) UpsertInput {
	return UpsertInput{
		Name: name,
		InputSchema: schemaWith(
			map[string]any{"name": "query", "type": "string", "required": true},
			// `mode` must be declared OPTIONAL: a contract field defaults to
			// required, and a required mode would make every call the model
			// forgets to annotate an invalid-args violation.
			map[string]any{"name": "mode", "type": "string", "required": false},
		),
		SideEffect: ReadOnly,
		Backing:    BackingNative,
		BackingRef: map[string]any{"kind": NativeKnowledgeSearch, "source_id": sourceID.String()},
	}
}

func TestKnowledgeSearchToolRequiresASourceAtSave(t *testing.T) {
	svc, _, _, orgID, _ := testService(t)
	// The source is a property of the CONFIGURATION. A tool with no source would
	// have to take one as an argument, which is exactly the design P-203 rejects.
	_, err := svc.Create(context.Background(), UpsertInput{
		OrgID: orgID, Name: "search_docs", SideEffect: ReadOnly, Backing: BackingNative,
		BackingRef: map[string]any{"kind": NativeKnowledgeSearch},
	})
	if err == nil {
		t.Fatal("expected a knowledge_search tool with no source_id to be refused at save")
	}
}

func TestKnowledgeSearchDispatchesWithTheConfiguredScope(t *testing.T) {
	svc, _, _, orgID, capID := testService(t)
	docs := &fakeDocs{}
	svc.SetDocumentSearcher(docs)
	sourceID, wsID := uuid.New(), uuid.New()
	in := knowledgeTool("search_sop", sourceID)
	in.BackingRef["source_version"] = float64(4)
	createGranted(t, svc, orgID, capID, in)

	out, err := svc.Dispatch(context.Background(), DispatchRequest{
		CapabilityID: capID, OrgID: orgID, WorkspaceID: wsID, ToolName: "search_sop",
		// The model supplies only the question — never the document.
		Args: map[string]any{"query": "how do I replace the fuse", "mode": "comprehensive"},
	})
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if out.Class != OutcomeOK {
		t.Fatalf("class = %s, want ok", out.Class)
	}
	if docs.calls != 1 {
		t.Fatalf("expected one search, got %d", docs.calls)
	}
	if docs.lastSrc != sourceID || docs.lastVer != 4 {
		t.Fatalf("scope came from somewhere other than backing_ref: src=%s ver=%d", docs.lastSrc, docs.lastVer)
	}
	if docs.lastWS != wsID {
		t.Fatalf("workspace must be the run's, got %s", docs.lastWS)
	}
	if docs.lastQuery != "how do I replace the fuse" || docs.lastMode != "comprehensive" {
		t.Fatalf("query/mode not forwarded: %q %q", docs.lastQuery, docs.lastMode)
	}
}

func TestKnowledgeSearchIgnoresAModelSuppliedSource(t *testing.T) {
	svc, _, _, orgID, capID := testService(t)
	docs := &fakeDocs{}
	svc.SetDocumentSearcher(docs)
	configured, attacker := uuid.New(), uuid.New()
	createGranted(t, svc, orgID, capID, knowledgeTool("search_sop", configured))

	_, err := svc.Dispatch(context.Background(), DispatchRequest{
		CapabilityID: capID, OrgID: orgID, WorkspaceID: uuid.New(), ToolName: "search_sop",
		Args: map[string]any{"query": "anything", "source_id": attacker.String()},
	})
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	// An undeclared argument is simply not part of the contract, so it can
	// never reach the backing — the scope stays the configured one.
	if docs.lastSrc != configured {
		t.Fatalf("a model-supplied source_id changed the scope: %s", docs.lastSrc)
	}
}

func TestKnowledgeSearchCrossWorkspaceRefusalIsAnObservation(t *testing.T) {
	svc, _, _, orgID, capID := testService(t)
	docs := &fakeDocs{err: domerr.New(domerr.CodeNotFound, "knowledge source not found")}
	svc.SetDocumentSearcher(docs)
	createGranted(t, svc, orgID, capID, knowledgeTool("search_sop", uuid.New()))

	out, err := svc.Dispatch(context.Background(), DispatchRequest{
		CapabilityID: capID, OrgID: orgID, WorkspaceID: uuid.New(), ToolName: "search_sop",
		Args: map[string]any{"query": "anything"},
	})
	if err != nil {
		t.Fatalf("dispatch must not error on a refusal: %v", err)
	}
	// The loop treats it as an observation and adapts; it is not a crash and not
	// a guardrail violation by the agent.
	if out.Class != OutcomeFailed {
		t.Fatalf("class = %s, want failed", out.Class)
	}
	if out.Class.IsViolation() {
		t.Fatal("a not-found source is not an agent guardrail violation")
	}
}
