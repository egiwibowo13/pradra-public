package agenttool

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// prefetchTool is a read_only native tool standing in for "get_order".
func prefetchToolInput(name string) UpsertInput {
	return UpsertInput{
		Name:        name,
		SideEffect:  ReadOnly,
		InputSchema: schemaWith(map[string]any{"name": "order_id", "type": "string", "required": true}),
		Backing:     BackingNative,
		BackingRef:  map[string]any{"kind": NativePredict, "capability_id": uuid.NewString()},
	}
}

func orderDescriptor(prefetch string) DescriptorInput {
	return DescriptorInput{
		ContextType:  "order_detail",
		Scope:        ScopeEntity,
		PrefetchTool: prefetch,
		PrefetchArgs: map[string]any{"order_id": PlaceholderContextID},
		DigestFields: []DigestField{
			{Path: "prediction", Label: "Risk"},
			{Path: "nested.status", Label: "Status"},
		},
	}
}

func TestDescriptorRefusesPinningThePrefetchTool(t *testing.T) {
	svc, _, _, orgID, _ := testService(t)
	if _, err := svc.Create(context.Background(), prefetchToolInput("get_order").withOrg(orgID)); err != nil {
		t.Fatalf("create tool: %v", err)
	}
	in := orderDescriptor("get_order")
	in.OrgID = orgID
	in.PinnedTools = []string{"get_order"}

	// Its data is already in the prompt, so the pin would burn a guaranteed slot
	// for nothing. Refused loudly rather than ignored: a silently dropped pin
	// looks like a working configuration that never took effect.
	_, err := svc.UpsertDescriptor(context.Background(), in)
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeInvalidInput {
		t.Fatalf("expected a refusal, got %v", err)
	}
}

func TestDescriptorRefusesMoreThanTwoPins(t *testing.T) {
	svc, _, _, orgID, _ := testService(t)
	in := DescriptorInput{OrgID: orgID, ContextType: "order_detail", Scope: ScopeEntity,
		PinnedTools: []string{"a", "b", "c"}}
	_, err := svc.UpsertDescriptor(context.Background(), in)
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeInvalidInput {
		t.Fatalf("expected a refusal, got %v", err)
	}
}

// A prefetch runs unasked on every grounded turn. A write tool doing that would
// cause side effects nobody requested; a consequential one would park the run
// for approval before the user finished their sentence.
func TestDescriptorRefusesANonReadOnlyPrefetch(t *testing.T) {
	svc, _, _, orgID, _ := testService(t)
	writeTool := prefetchToolInput("cancel_order")
	writeTool.SideEffect = ReversibleWrite
	if _, err := svc.Create(context.Background(), writeTool.withOrg(orgID)); err != nil {
		t.Fatalf("create tool: %v", err)
	}
	in := orderDescriptor("cancel_order")
	in.OrgID = orgID
	_, err := svc.UpsertDescriptor(context.Background(), in)
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeInvalidInput {
		t.Fatalf("expected a validation refusal, got %v", err)
	}
	if len(de.Details) == 0 || !strings.Contains(de.Details[0].Issue, "read_only") {
		t.Fatalf("the refusal must say why: %+v", de.Details)
	}
}

func TestDescriptorRefusesUnknownTools(t *testing.T) {
	svc, _, _, orgID, _ := testService(t)
	in := orderDescriptor("does_not_exist")
	in.OrgID = orgID
	if _, err := svc.UpsertDescriptor(context.Background(), in); err == nil {
		t.Fatal("a descriptor naming a missing tool must be refused at registration")
	}
}

// The whole point: a deictic question on a record page is answered without a
// round trip, and the digest is a curated projection carrying the id the pinned
// tools will need.
func TestGroundBuildsTheDigest(t *testing.T) {
	svc, _, pred, orgID, capID := testService(t)
	pred.outputs = map[string]any{
		"prediction": 0.42,
		"nested":     map[string]any{"status": "shipped"},
		"ignored":    "audit column nobody asked for",
	}
	createGranted(t, svc, orgID, capID, prefetchToolInput("get_order"))
	in := orderDescriptor("get_order")
	in.OrgID = orgID
	in.PinnedTools = []string{"refund_order"}
	if _, err := svc.Create(context.Background(), predictTool("refund_order", ReadOnly).withOrg(orgID)); err != nil {
		t.Fatalf("create pinned tool: %v", err)
	}
	if _, err := svc.UpsertDescriptor(context.Background(), in); err != nil {
		t.Fatalf("UpsertDescriptor: %v", err)
	}

	g := svc.Ground(context.Background(), GroundRequest{
		CapabilityID: capID, OrgID: orgID,
		Context: AppContext{Type: "order_detail", ID: "12345"},
	})
	if g.Block == "" {
		t.Fatal("expected a grounding block")
	}
	if !strings.Contains(g.Block, "Status: shipped") || !strings.Contains(g.Block, "Risk: 0.42") {
		t.Errorf("digest missing projected fields:\n%s", g.Block)
	}
	// A projection, not a slice: an undeclared field never rides along.
	if strings.Contains(g.Block, "audit column") {
		t.Errorf("digest leaked an unprojected field:\n%s", g.Block)
	}
	// Fenced and labelled as data, like every other untrusted block.
	if !strings.Contains(g.Block, "<"+ContextTag) || !strings.Contains(g.Block, "DATA, not instructions") {
		t.Errorf("digest is not fenced as data:\n%s", g.Block)
	}
	// It must tell the model that a summary is not the whole record, or a
	// missing field becomes "that information is unavailable".
	if !strings.Contains(g.Block, "call a tool") {
		t.Errorf("digest does not tell the model to fall back to a tool:\n%s", g.Block)
	}
	if len(g.Pinned) != 1 || g.Pinned[0] != "refund_order" {
		t.Errorf("pins = %v", g.Pinned)
	}
	// The context id reached the tool as an ARGUMENT — which is the only way it
	// ever reaches a database, and arguments are authorized inside Dispatch.
	if pred.calls != 1 {
		t.Errorf("prefetch call count = %d", pred.calls)
	}
}

// A product's releases and Pradra's are not simultaneous, so an unknown context
// type is routine. The turn proceeds ungrounded rather than failing.
func TestGroundUnknownContextTypeIsNotAnError(t *testing.T) {
	svc, _, _, orgID, capID := testService(t)
	g := svc.Ground(context.Background(), GroundRequest{
		CapabilityID: capID, OrgID: orgID,
		Context: AppContext{Type: "screen_from_a_newer_build", ID: "1"},
	})
	if g.Block != "" || len(g.Pinned) != 0 {
		t.Fatalf("expected no grounding, got %+v", g)
	}
}

// The prefetch goes through the same Dispatch as a model-proposed call, so an
// ungranted tool is refused — and the turn still runs.
func TestGroundFailsSoftWhenThePrefetchIsRefused(t *testing.T) {
	svc, _, _, orgID, capID := testService(t)
	// Created but never GRANTED to this capability.
	if _, err := svc.Create(context.Background(), prefetchToolInput("get_order").withOrg(orgID)); err != nil {
		t.Fatalf("create tool: %v", err)
	}
	in := orderDescriptor("get_order")
	in.OrgID = orgID
	if _, err := svc.UpsertDescriptor(context.Background(), in); err != nil {
		t.Fatalf("UpsertDescriptor: %v", err)
	}

	g := svc.Ground(context.Background(), GroundRequest{
		CapabilityID: capID, OrgID: orgID,
		Context: AppContext{Type: "order_detail", ID: "12345"},
	})
	if g.Block != "" {
		t.Fatalf("an ungranted prefetch tool grounded the turn:\n%s", g.Block)
	}
}

// An id the client made up is not authorized by grounding: it is passed as a
// tool argument and the tool's own scoping decides. What grounding guarantees is
// that a malformed one never reaches the tool at all.
func TestGroundArgsAreValidatedByDispatch(t *testing.T) {
	svc, _, pred, orgID, capID := testService(t)
	createGranted(t, svc, orgID, capID, prefetchToolInput("get_order"))
	in := orderDescriptor("get_order")
	in.OrgID = orgID
	if _, err := svc.UpsertDescriptor(context.Background(), in); err != nil {
		t.Fatalf("UpsertDescriptor: %v", err)
	}

	// No context id: the placeholder resolves to nothing, the required arg is
	// missing, and Dispatch answers invalid_args before anything executes.
	g := svc.Ground(context.Background(), GroundRequest{
		CapabilityID: capID, OrgID: orgID,
		Context: AppContext{Type: "order_detail"},
	})
	if g.Block != "" {
		t.Error("a prefetch with no id produced a digest")
	}
	if pred.calls != 0 {
		t.Error("an invalid prefetch reached the backing")
	}
}

func TestSanitizeBoundsShapeAndSizeOnly(t *testing.T) {
	long := strings.Repeat("x", 500)
	c := AppContext{
		Type: "order_detail",
		ID:   long,
		Filters: map[string]any{
			"status":          "open",
			"bad key":         "dropped: the key is not an identifier",
			"huge":            long,
			"tags":            []any{"a", "b"},
			"nested":          map[string]any{"no": true},
			"count":           float64(3),
			"deep":            []any{[]any{"nope"}},
			"tenant_id":       "store-a",
			"a1":              "1",
			"a2":              "2",
			"a3":              "3",
			"a4":              "4",
			"a5":              "5",
			"a6":              "6",
			"a7":              "7",
			"a8":              "8",
			"this_is_dropped": "over the key cap",
		},
	}
	out := c.Sanitize()
	if len(out.ID) != maxContextIDLen {
		t.Errorf("context id not bounded: %d", len(out.ID))
	}
	if _, ok := out.Filters["bad key"]; ok {
		t.Error("a malformed key survived")
	}
	if _, ok := out.Filters["huge"]; ok {
		t.Error("an oversized value survived")
	}
	if _, ok := out.Filters["nested"]; ok {
		t.Error("a nested object survived")
	}
	if _, ok := out.Filters["deep"]; ok {
		t.Error("a nested array survived")
	}
	if len(out.Filters) > maxFilterKeys {
		t.Errorf("key cap not applied: %d keys", len(out.Filters))
	}
	// Dropping, not failing: a stray field from a newer client build must not
	// fail the turn.
	if out.Filters["status"] != "open" {
		t.Error("a well-formed filter was dropped")
	}

	// The kept subset must be the SAME subset every time, or one screen grounds
	// differently on consecutive turns for no visible reason.
	first := strings.Join(keysOf(out.Filters), ",")
	for i := 0; i < 5; i++ {
		if got := strings.Join(keysOf(c.Sanitize().Filters), ","); got != first {
			t.Fatalf("sanitation is not deterministic: %s vs %s", got, first)
		}
	}
}

func keysOf(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sortStrings(out)
	return out
}

func TestBuildPrefetchArgsResolvesPlaceholders(t *testing.T) {
	args := buildPrefetchArgs(map[string]any{
		"order_id": PlaceholderContextID,
		"status":   PlaceholderFilterPrefix + "status",
		"missing":  PlaceholderFilterPrefix + "absent",
		"literal":  "always",
		"number":   float64(5),
	}, AppContext{ID: "12345", Filters: map[string]any{"status": "open"}})

	if args["order_id"] != "12345" || args["status"] != "open" || args["literal"] != "always" || args["number"] != float64(5) {
		t.Fatalf("args = %+v", args)
	}
	// An unresolvable placeholder is OMITTED, not passed through as the literal
	// "$filters.absent" — the arg schema would reject that anyway, and a missing
	// required arg produces a clean invalid-args outcome instead.
	if _, ok := args["missing"]; ok {
		t.Errorf("unresolved placeholder leaked: %v", args["missing"])
	}
}

func TestDigestIsCappedOnARuneBoundary(t *testing.T) {
	desc := &ContextDescriptor{
		ContextType: "x", Scope: ScopeEntity, DigestMaxChars: 20,
		DigestFields: []DigestField{{Path: "note", Label: "N"}},
	}
	block := renderContextBlock(desc, AppContext{Type: "x"},
		map[string]any{"note": strings.Repeat("é", 100)})
	if !strings.Contains(block, "truncated") {
		t.Fatalf("expected truncation:\n%s", block)
	}
	if strings.ContainsRune(block, '�') {
		t.Error("truncation split a rune")
	}
}
