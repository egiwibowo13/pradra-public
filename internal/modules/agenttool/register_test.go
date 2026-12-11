package agenttool

import (
	"context"
	"testing"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// fakePools satisfies WorkerPoolLookup with one known pool.
type fakePools struct {
	id   uuid.UUID
	name string
}

func (f *fakePools) LookupPool(_ context.Context, _ uuid.UUID, name string) (uuid.UUID, error) {
	if name == f.name {
		return f.id, nil
	}
	return uuid.UUID{}, domerr.New(domerr.CodeNotFound, "tool worker pool not found")
}

func registerFixture(t *testing.T) (*Service, *fakeRepo, uuid.UUID, uuid.UUID) {
	t.Helper()
	repo := newFakeRepo()
	svc := NewService(repo)
	poolID := uuid.New()
	svc.SetWorkerPoolLookup(&fakePools{id: poolID, name: "acme"})
	return svc, repo, uuid.New(), poolID
}

func manifestInput(orgID, poolID uuid.UUID, tools ...ManifestTool) RegisterManifestInput {
	return RegisterManifestInput{OrgID: orgID, PoolID: poolID, Pool: "acme", Tools: tools}
}

func readOnlyTool(name string) ManifestTool {
	return ManifestTool{Name: name, Description: "d", SideEffect: ReadOnly, CostWeight: 1}
}

func TestRegisterManifestCreatesAndIsIdempotent(t *testing.T) {
	svc, _, orgID, poolID := registerFixture(t)
	in := manifestInput(orgID, poolID, readOnlyTool("get_order_status"))

	res, err := svc.RegisterManifest(context.Background(), in)
	if err != nil {
		t.Fatalf("first register: %v", err)
	}
	if len(res.Created) != 1 || res.Created[0] != "get_order_status" {
		t.Fatalf("want 1 created, got %+v", res)
	}

	// A worker restart with an identical manifest must write nothing: otherwise
	// every deploy churns updated_at and floods the audit log.
	res, err = svc.RegisterManifest(context.Background(), in)
	if err != nil {
		t.Fatalf("second register: %v", err)
	}
	if len(res.Unchanged) != 1 || len(res.Created) != 0 || len(res.Updated) != 0 {
		t.Fatalf("re-register should be a no-op, got %+v", res)
	}
}

// Fence 1: auto-registration writes DEFINITIONS, never grants. A worker that
// can connect must not be able to widen what a running agent may call.
func TestRegisterManifestNeverCreatesGrants(t *testing.T) {
	svc, repo, orgID, poolID := registerFixture(t)
	capID := uuid.New()

	if _, err := svc.RegisterManifest(context.Background(),
		manifestInput(orgID, poolID, readOnlyTool("get_order_status"))); err != nil {
		t.Fatalf("register: %v", err)
	}
	if got := len(repo.grants[capID]); got != 0 {
		t.Fatalf("registration granted %d tools; grants must stay human-authored", got)
	}
	// And the tool is genuinely unreachable until a human grants it.
	if _, err := repo.GetGranted(context.Background(), capID, "get_order_status"); err == nil {
		t.Fatal("tool resolved for a capability that was never granted it")
	}
}

// Fence 2: weakening the side-effect class would remove the human-approval gate
// by editing one string.
func TestRegisterManifestRefusesSideEffectWeakening(t *testing.T) {
	svc, _, orgID, poolID := registerFixture(t)
	strong := ManifestTool{Name: "issue_refund", SideEffect: Consequential, CostWeight: 1}
	if _, err := svc.RegisterManifest(context.Background(), manifestInput(orgID, poolID, strong)); err != nil {
		t.Fatalf("register: %v", err)
	}

	weak := ManifestTool{Name: "issue_refund", SideEffect: ReadOnly, CostWeight: 1}
	_, err := svc.RegisterManifest(context.Background(), manifestInput(orgID, poolID, weak))
	if err == nil {
		t.Fatal("weakening consequential -> read_only was accepted")
	}
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("want CONFLICT, got %v", err)
	}
}

// Strengthening is the safe direction and must stay allowed, or a developer
// cannot fix a mis-declared tool without console access.
func TestRegisterManifestAllowsStrengthening(t *testing.T) {
	svc, _, orgID, poolID := registerFixture(t)
	if _, err := svc.RegisterManifest(context.Background(),
		manifestInput(orgID, poolID, readOnlyTool("wipe_cache"))); err != nil {
		t.Fatalf("register: %v", err)
	}
	strong := ManifestTool{Name: "wipe_cache", SideEffect: Consequential, CostWeight: 1}
	res, err := svc.RegisterManifest(context.Background(), manifestInput(orgID, poolID, strong))
	if err != nil {
		t.Fatalf("strengthening refused: %v", err)
	}
	if len(res.Updated) != 1 {
		t.Fatalf("want 1 updated, got %+v", res)
	}
}

// Fence 3: an RBAC requirement never disappears silently.
func TestRegisterManifestRefusesPermissionDrop(t *testing.T) {
	svc, _, orgID, poolID := registerFixture(t)
	guarded := ManifestTool{Name: "issue_refund", SideEffect: Consequential,
		Permission: "manage:refund", CostWeight: 1}
	if _, err := svc.RegisterManifest(context.Background(), manifestInput(orgID, poolID, guarded)); err != nil {
		t.Fatalf("register: %v", err)
	}

	bare := ManifestTool{Name: "issue_refund", SideEffect: Consequential, CostWeight: 1}
	_, err := svc.RegisterManifest(context.Background(), manifestInput(orgID, poolID, bare))
	if err == nil {
		t.Fatal("dropping a required permission was accepted")
	}
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("want CONFLICT, got %v", err)
	}
}

// Fence 4: a tool the worker stopped declaring is disabled, not deleted, so
// grants survive and rolling the deploy back restores it.
func TestRegisterManifestDisablesRatherThanDeletes(t *testing.T) {
	svc, repo, orgID, poolID := registerFixture(t)
	both := manifestInput(orgID, poolID, readOnlyTool("a"), readOnlyTool("b"))
	if _, err := svc.RegisterManifest(context.Background(), both); err != nil {
		t.Fatalf("register: %v", err)
	}

	res, err := svc.RegisterManifest(context.Background(),
		manifestInput(orgID, poolID, readOnlyTool("a")))
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if len(res.Disabled) != 1 || res.Disabled[0] != "b" {
		t.Fatalf("want b disabled, got %+v", res)
	}
	tools, _ := repo.ListByPool(context.Background(), poolID)
	if len(tools) != 2 {
		t.Fatalf("disabled tool was deleted: %d rows remain", len(tools))
	}
	var b *Tool
	for _, tl := range tools {
		if tl.Name == "b" {
			b = tl
		}
	}
	if b == nil || b.Status != StatusDisabled {
		t.Fatalf("tool b should be disabled, got %+v", b)
	}

	// Rolling the deploy back re-enables it.
	res, err = svc.RegisterManifest(context.Background(), both)
	if err != nil {
		t.Fatalf("re-register: %v", err)
	}
	if len(res.Updated) != 1 || res.Updated[0] != "b" {
		t.Fatalf("want b re-enabled, got %+v", res)
	}
}

// A console-authored tool must never be captured by an SDK worker that happens
// to declare the same name.
func TestRegisterManifestRefusesConsoleToolTakeover(t *testing.T) {
	svc, _, orgID, poolID := registerFixture(t)
	if _, err := svc.Create(context.Background(), UpsertInput{
		OrgID: orgID, Name: "get_order_status", SideEffect: ReadOnly,
		Backing: BackingNative, BackingRef: map[string]any{"kind": NativeDatasetStats},
	}); err != nil {
		t.Fatalf("console create: %v", err)
	}

	_, err := svc.RegisterManifest(context.Background(),
		manifestInput(orgID, poolID, readOnlyTool("get_order_status")))
	if err == nil {
		t.Fatal("SDK worker took over a console-authored tool")
	}
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("want CONFLICT, got %v", err)
	}
}

// An unknown side-effect class must rank as the STRONGEST, so a typo can never
// be the thing that lowers a gate.
func TestUnknownSideEffectRanksStrongest(t *testing.T) {
	if sideEffectRank("typo") <= sideEffectRank(Consequential) {
		t.Fatal("an unrecognized class must not compare as weaker than consequential")
	}
}
