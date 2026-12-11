package agenttool

import (
	"testing"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Routing metadata and descriptors both round-trip through Postgres arrays and
// jsonb, and the descriptor upsert has to hit a PARTIAL unique index — the kind
// of SQL that compiles fine and fails on the first real write.
func TestRoutingAndDescriptorsRoundTripOnRealPostgres(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	repo := NewRepository(pool)
	orgID, _ := seedCapability(t, pool, ctx)

	tool, err := repo.Create(ctx, UpsertInput{
		OrgID:      orgID,
		Name:       "get_order_" + orgID.String()[:8],
		SideEffect: ReadOnly,
		Backing:    BackingNative,
		BackingRef: map[string]any{"kind": NativeDatasetStats},
		Status:     StatusEnabled,
		Routing: Routing{
			Keywords: []string{"order", "shipment"},
			Patterns: []string{`\bord-\d+\b`},
			Priority: 7,
			Fallback: true,
		},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	read, err := repo.Get(ctx, tool.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if len(read.Routing.Keywords) != 2 || read.Routing.Keywords[0] != "order" {
		t.Errorf("keywords did not round-trip: %+v", read.Routing)
	}
	if len(read.Routing.Patterns) != 1 || read.Routing.Priority != 7 || !read.Routing.Fallback {
		t.Errorf("routing did not round-trip: %+v", read.Routing)
	}

	// A tool created without routing must read back as empty slices, not NULL —
	// the column defaults exist precisely so a scan cannot fail on old rows.
	plain, err := repo.Create(ctx, UpsertInput{
		OrgID: orgID, Name: "plain_" + orgID.String()[:8], SideEffect: ReadOnly,
		Backing: BackingNative, BackingRef: map[string]any{"kind": NativeDatasetStats},
		Status: StatusEnabled,
	})
	if err != nil {
		t.Fatalf("Create plain: %v", err)
	}
	if len(plain.Routing.Keywords) != 0 || plain.Routing.Priority != 0 {
		t.Errorf("unset routing = %+v", plain.Routing)
	}

	// Descriptors: re-registering the same context type must UPDATE, since a
	// code-first product re-registers on every deploy.
	in := DescriptorInput{
		OrgID: orgID, ContextType: "order_detail", Scope: ScopeEntity,
		PinnedTools: []string{tool.Name}, PrefetchTool: tool.Name,
		PrefetchArgs:   map[string]any{"order_id": PlaceholderContextID},
		DigestFields:   []DigestField{{Path: "status", Label: "Status"}},
		DigestMaxChars: 500,
	}
	first, err := repo.UpsertDescriptor(ctx, in)
	if err != nil {
		t.Fatalf("UpsertDescriptor: %v", err)
	}
	in.DigestMaxChars = 900
	second, err := repo.UpsertDescriptor(ctx, in)
	if err != nil {
		t.Fatalf("re-register: %v", err)
	}
	if first.ID != second.ID {
		t.Errorf("re-registration created a second row (%s vs %s)", first.ID, second.ID)
	}
	if second.DigestMaxChars != 900 {
		t.Errorf("update did not apply: %d", second.DigestMaxChars)
	}

	got, err := repo.GetDescriptor(ctx, orgID, "ORDER_DETAIL") // case-insensitive
	if err != nil {
		t.Fatalf("GetDescriptor: %v", err)
	}
	if got.PrefetchArgs["order_id"] != PlaceholderContextID || len(got.DigestFields) != 1 {
		t.Errorf("descriptor jsonb did not round-trip: %+v", got)
	}
	if len(got.PinnedTools) != 1 || got.PinnedTools[0] != tool.Name {
		t.Errorf("pinned tools did not round-trip: %+v", got.PinnedTools)
	}

	if err := repo.DeleteDescriptor(ctx, orgID, "order_detail"); err != nil {
		t.Fatalf("DeleteDescriptor: %v", err)
	}
	if _, err := repo.GetDescriptor(ctx, orgID, "order_detail"); domerr.As(err) == nil ||
		domerr.As(err).Code != domerr.CodeNotFound {
		t.Fatalf("expected not-found after delete, got %v", err)
	}
	// A soft-deleted descriptor must not block re-registering the same type —
	// the unique index is partial for exactly this reason.
	if _, err := repo.UpsertDescriptor(ctx, in); err != nil {
		t.Fatalf("re-register after delete: %v", err)
	}
	_ = plain
}
