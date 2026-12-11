package agenttool

import (
	"context"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// fakeRepo is an in-memory Repository.
type fakeRepo struct {
	tools       map[uuid.UUID]*Tool
	grants      map[uuid.UUID][]uuid.UUID // capability -> tool ids
	descriptors map[string]*ContextDescriptor
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{
		tools:       map[uuid.UUID]*Tool{},
		grants:      map[uuid.UUID][]uuid.UUID{},
		descriptors: map[string]*ContextDescriptor{},
	}
}

func (f *fakeRepo) Create(_ context.Context, in UpsertInput) (*Tool, error) {
	t := &Tool{
		ID: uuid.New(), OrgID: in.OrgID, Name: in.Name, Description: in.Description,
		InputSchema: in.InputSchema, OutputSchema: in.OutputSchema,
		SideEffect: in.SideEffect, CostWeight: in.CostWeight, Permission: in.Permission,
		Backing: in.Backing, BackingRef: in.BackingRef, Status: in.Status,
		ManagedBy: in.ManagedBy, WorkerPoolID: in.WorkerPoolID, Routing: in.Routing,
	}
	f.tools[t.ID] = t
	return t, nil
}

func descriptorKey(orgID uuid.UUID, contextType string) string {
	return orgID.String() + "/" + strings.ToLower(contextType)
}

func (f *fakeRepo) UpsertDescriptor(_ context.Context, in DescriptorInput) (*ContextDescriptor, error) {
	d := &ContextDescriptor{
		ID: uuid.New(), OrgID: in.OrgID, ContextType: in.ContextType, Scope: in.Scope,
		PinnedTools: in.PinnedTools, PrefetchTool: in.PrefetchTool, PrefetchArgs: in.PrefetchArgs,
		DigestFields: in.DigestFields, DigestMaxChars: in.DigestMaxChars,
	}
	f.descriptors[descriptorKey(in.OrgID, in.ContextType)] = d
	return d, nil
}

func (f *fakeRepo) GetDescriptor(_ context.Context, orgID uuid.UUID, contextType string) (*ContextDescriptor, error) {
	d, ok := f.descriptors[descriptorKey(orgID, contextType)]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "app context descriptor not found")
	}
	return d, nil
}

func (f *fakeRepo) ListDescriptors(_ context.Context, orgID uuid.UUID) ([]*ContextDescriptor, error) {
	var out []*ContextDescriptor
	for _, d := range f.descriptors {
		if d.OrgID == orgID {
			out = append(out, d)
		}
	}
	return out, nil
}

func (f *fakeRepo) DeleteDescriptor(_ context.Context, orgID uuid.UUID, contextType string) error {
	key := descriptorKey(orgID, contextType)
	if _, ok := f.descriptors[key]; !ok {
		return domerr.New(domerr.CodeNotFound, "app context descriptor not found")
	}
	delete(f.descriptors, key)
	return nil
}

func (f *fakeRepo) Get(_ context.Context, id uuid.UUID) (*Tool, error) {
	t, ok := f.tools[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "agent tool not found")
	}
	return t, nil
}

func (f *fakeRepo) GetByName(_ context.Context, orgID uuid.UUID, name string) (*Tool, error) {
	for _, t := range f.tools {
		if t.OrgID == orgID && strings.EqualFold(t.Name, name) {
			return t, nil
		}
	}
	return nil, domerr.New(domerr.CodeNotFound, "agent tool not found")
}

func (f *fakeRepo) List(_ context.Context, p ListParams) ([]*Tool, int, error) {
	var out []*Tool
	for _, t := range f.tools {
		if t.OrgID == p.OrgID {
			out = append(out, t)
		}
	}
	return out, len(out), nil
}

func (f *fakeRepo) Update(_ context.Context, id uuid.UUID, in UpsertInput) (*Tool, error) {
	t, ok := f.tools[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "agent tool not found")
	}
	t.Name, t.SideEffect, t.Status = in.Name, in.SideEffect, in.Status
	t.InputSchema, t.OutputSchema, t.BackingRef = in.InputSchema, in.OutputSchema, in.BackingRef
	t.Backing, t.Permission, t.CostWeight = in.Backing, in.Permission, in.CostWeight
	t.Description, t.ManagedBy, t.WorkerPoolID = in.Description, in.ManagedBy, in.WorkerPoolID
	return t, nil
}

func (f *fakeRepo) Delete(_ context.Context, id uuid.UUID) error {
	delete(f.tools, id)
	return nil
}

func (f *fakeRepo) Grant(_ context.Context, capabilityID, toolID uuid.UUID, _ *uuid.UUID) (*Grant, error) {
	f.grants[capabilityID] = append(f.grants[capabilityID], toolID)
	return &Grant{ID: uuid.New(), CapabilityID: capabilityID, ToolID: toolID}, nil
}

func (f *fakeRepo) Revoke(_ context.Context, capabilityID, toolID uuid.UUID) error {
	ids := f.grants[capabilityID]
	for i, id := range ids {
		if id == toolID {
			f.grants[capabilityID] = append(ids[:i], ids[i+1:]...)
			return nil
		}
	}
	return domerr.New(domerr.CodeNotFound, "grant not found")
}

func (f *fakeRepo) ListGrants(_ context.Context, capabilityID uuid.UUID) ([]*Grant, error) {
	var out []*Grant
	for _, id := range f.grants[capabilityID] {
		out = append(out, &Grant{CapabilityID: capabilityID, ToolID: id, Tool: f.tools[id]})
	}
	return out, nil
}

func (f *fakeRepo) GetGranted(_ context.Context, capabilityID uuid.UUID, name string) (*Tool, error) {
	for _, id := range f.grants[capabilityID] {
		if t := f.tools[id]; t != nil && strings.EqualFold(t.Name, name) {
			return t, nil
		}
	}
	return nil, domerr.New(domerr.CodeNotFound, "tool is not granted to this capability")
}

func (f *fakeRepo) ListByPool(_ context.Context, poolID uuid.UUID) ([]*Tool, error) {
	var out []*Tool
	for _, t := range f.tools {
		if t.WorkerPoolID != nil && *t.WorkerPoolID == poolID {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (f *fakeRepo) SetStatus(_ context.Context, id uuid.UUID, status Status, _ *uuid.UUID) error {
	t := f.tools[id]
	if t == nil {
		return domerr.New(domerr.CodeNotFound, "agent tool not found")
	}
	t.Status = status
	return nil
}

type fakePredictor struct {
	calls   int
	outputs map[string]any
	err     error
}

func (p *fakePredictor) Predict(_ context.Context, _ uuid.UUID, _ map[string]any) (map[string]any, error) {
	p.calls++
	return p.outputs, p.err
}

type fakeAuthz struct{ allow bool }

func (a fakeAuthz) Check(_ context.Context, _ uuid.UUID, _, _ string, _ []uuid.UUID) (bool, error) {
	return a.allow, nil
}

type staticOrgResolver struct{ org uuid.UUID }

func (r staticOrgResolver) OrgOfCapability(context.Context, uuid.UUID) (uuid.UUID, error) {
	return r.org, nil
}

func schemaWith(fields ...map[string]any) map[string]any {
	arr := make([]any, 0, len(fields))
	for _, f := range fields {
		arr = append(arr, f)
	}
	return map[string]any{"inputs": arr}
}

func testService(t *testing.T) (*Service, *fakeRepo, *fakePredictor, uuid.UUID, uuid.UUID) {
	t.Helper()
	repo := newFakeRepo()
	svc := NewService(repo)
	orgID := uuid.New()
	capID := uuid.New()
	svc.SetOrgResolver(staticOrgResolver{org: orgID})
	pred := &fakePredictor{outputs: map[string]any{"prediction": 0.42}}
	svc.SetPredictor(pred)
	return svc, repo, pred, orgID, capID
}

func createGranted(t *testing.T, svc *Service, orgID, capID uuid.UUID, in UpsertInput) *Tool {
	t.Helper()
	in.OrgID = orgID
	tool, err := svc.Create(context.Background(), in)
	if err != nil {
		t.Fatalf("create tool: %v", err)
	}
	if _, err := svc.Grant(context.Background(), capID, tool.ID, nil); err != nil {
		t.Fatalf("grant: %v", err)
	}
	return tool
}

func predictTool(name string, se SideEffect) UpsertInput {
	return UpsertInput{
		Name:        name,
		InputSchema: schemaWith(map[string]any{"name": "amount", "type": "number", "required": true}),
		SideEffect:  se,
		Backing:     BackingNative,
		BackingRef:  map[string]any{"kind": NativePredict, "capability_id": uuid.NewString()},
	}
}

func TestValidateRefusesBadTools(t *testing.T) {
	svc, _, _, orgID, _ := testService(t)
	cases := []UpsertInput{
		{OrgID: orgID, Name: "x", SideEffect: "explosive", Backing: BackingNative,
			BackingRef: map[string]any{"kind": NativeDatasetStats}},
		{OrgID: orgID, Name: "x", SideEffect: ReadOnly, Backing: "webhook"},
		{OrgID: orgID, Name: "x", SideEffect: ReadOnly, Backing: BackingNative,
			BackingRef: map[string]any{"kind": "rm_rf"}},
		{OrgID: orgID, Name: "x", SideEffect: ReadOnly, Backing: BackingConnector},
		{OrgID: orgID, Name: "x", SideEffect: ReadOnly, Backing: BackingPlugin},
		{OrgID: orgID, Name: "x", SideEffect: ReadOnly, Backing: BackingNative,
			BackingRef:  map[string]any{"kind": NativeDatasetStats},
			InputSchema: schemaWith(map[string]any{"name": "d", "type": "blob"})},
		{OrgID: orgID, Name: "", SideEffect: ReadOnly, Backing: BackingNative,
			BackingRef: map[string]any{"kind": NativeDatasetStats}},
	}
	for i, in := range cases {
		if _, err := svc.Create(context.Background(), in); err == nil {
			t.Errorf("case %d: expected validation error, got nil", i)
		}
	}
}

func TestDispatchUngrantedToolIsNotResolvable(t *testing.T) {
	svc, _, pred, orgID, capID := testService(t)
	// The tool exists in the org but was never granted to the capability.
	if _, err := svc.Create(context.Background(), func() UpsertInput {
		in := predictTool("lookup", ReadOnly)
		in.OrgID = orgID
		return in
	}()); err != nil {
		t.Fatalf("create: %v", err)
	}
	out, err := svc.Dispatch(context.Background(), DispatchRequest{
		CapabilityID: capID, OrgID: orgID, ToolName: "lookup",
		Args: map[string]any{"amount": 10.0},
	})
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if out.Class != OutcomeNotAllowed {
		t.Fatalf("class = %s, want not_allowed", out.Class)
	}
	if !out.Class.IsViolation() {
		t.Fatal("ungranted tool must count as a violation")
	}
	if pred.calls != 0 {
		t.Fatal("ungranted tool must never execute")
	}
}

func TestDispatchInvalidArgsNeverExecutes(t *testing.T) {
	svc, _, pred, orgID, capID := testService(t)
	createGranted(t, svc, orgID, capID, predictTool("lookup", ReadOnly))

	for _, args := range []map[string]any{
		{},                // missing required
		{"amount": "ten"}, // wrong type
		{"amount": true},  // wrong type
	} {
		out, err := svc.Dispatch(context.Background(), DispatchRequest{
			CapabilityID: capID, OrgID: orgID, ToolName: "lookup", Args: args,
		})
		if err != nil {
			t.Fatalf("dispatch: %v", err)
		}
		if out.Class != OutcomeInvalidArgs {
			t.Fatalf("class = %s, want invalid_args (args=%v)", out.Class, args)
		}
		if len(out.Details) == 0 {
			t.Fatal("invalid args must carry field details")
		}
	}
	if pred.calls != 0 {
		t.Fatalf("invalid args executed the backing %d times", pred.calls)
	}
}

func TestDispatchReadOnlyRunsFreely(t *testing.T) {
	svc, _, pred, orgID, capID := testService(t)
	createGranted(t, svc, orgID, capID, predictTool("lookup", ReadOnly))
	out, err := svc.Dispatch(context.Background(), DispatchRequest{
		CapabilityID: capID, OrgID: orgID, ToolName: "lookup",
		Args: map[string]any{"amount": 10.0},
	})
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if out.Class != OutcomeOK || pred.calls != 1 {
		t.Fatalf("class=%s calls=%d, want ok/1", out.Class, pred.calls)
	}
	if out.Output["prediction"] != 0.42 {
		t.Fatalf("output = %v", out.Output)
	}
}

func TestDispatchConsequentialAlwaysRequiresApproval(t *testing.T) {
	svc, _, pred, orgID, capID := testService(t)
	createGranted(t, svc, orgID, capID, predictTool("create_work_order", Consequential))

	out, err := svc.Dispatch(context.Background(), DispatchRequest{
		CapabilityID: capID, OrgID: orgID, ToolName: "create_work_order",
		Args: map[string]any{"amount": 10.0},
		// Even the config opt-in for writes does not cover consequential.
		AllowReversibleWrite: true,
	})
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if out.Class != OutcomeApprovalRequired || pred.calls != 0 {
		t.Fatalf("class=%s calls=%d, want approval_required/0", out.Class, pred.calls)
	}

	// With a recorded approval it executes.
	approver := uuid.New()
	out, err = svc.Dispatch(context.Background(), DispatchRequest{
		CapabilityID: capID, OrgID: orgID, ToolName: "create_work_order",
		Args: map[string]any{"amount": 10.0}, ApprovedBy: &approver,
	})
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if out.Class != OutcomeOK || pred.calls != 1 {
		t.Fatalf("approved dispatch: class=%s calls=%d, want ok/1", out.Class, pred.calls)
	}
}

func TestDispatchReversibleWriteNeedsOptIn(t *testing.T) {
	svc, _, pred, orgID, capID := testService(t)
	createGranted(t, svc, orgID, capID, predictTool("update_note", ReversibleWrite))

	out, _ := svc.Dispatch(context.Background(), DispatchRequest{
		CapabilityID: capID, OrgID: orgID, ToolName: "update_note",
		Args: map[string]any{"amount": 1.0},
	})
	if out.Class != OutcomeNotAllowed || pred.calls != 0 {
		t.Fatalf("class=%s calls=%d, want not_allowed/0", out.Class, pred.calls)
	}
	out, _ = svc.Dispatch(context.Background(), DispatchRequest{
		CapabilityID: capID, OrgID: orgID, ToolName: "update_note",
		Args: map[string]any{"amount": 1.0}, AllowReversibleWrite: true,
	})
	if out.Class != OutcomeOK || pred.calls != 1 {
		t.Fatalf("class=%s calls=%d, want ok/1", out.Class, pred.calls)
	}
}

func TestDispatchDryRunSkipsSideEffects(t *testing.T) {
	svc, _, pred, orgID, capID := testService(t)
	createGranted(t, svc, orgID, capID, predictTool("write_it", ReversibleWrite))
	createGranted(t, svc, orgID, capID, predictTool("commit_it", Consequential))
	createGranted(t, svc, orgID, capID, predictTool("read_it", ReadOnly))

	for _, name := range []string{"write_it", "commit_it"} {
		out, _ := svc.Dispatch(context.Background(), DispatchRequest{
			CapabilityID: capID, OrgID: orgID, ToolName: name,
			Args: map[string]any{"amount": 1.0}, DryRun: true, AllowReversibleWrite: true,
		})
		if out.Class != OutcomeNotExecuted {
			t.Fatalf("%s: class=%s, want not_executed", name, out.Class)
		}
		if out.Class.IsViolation() {
			t.Fatalf("%s: dry-run skip must not count as a violation", name)
		}
	}
	if pred.calls != 0 {
		t.Fatal("dry run executed a side-effectful backing")
	}
	// read_only still runs in a dry run.
	out, _ := svc.Dispatch(context.Background(), DispatchRequest{
		CapabilityID: capID, OrgID: orgID, ToolName: "read_it",
		Args: map[string]any{"amount": 1.0}, DryRun: true,
	})
	if out.Class != OutcomeOK || pred.calls != 1 {
		t.Fatalf("read_only in dry run: class=%s calls=%d, want ok/1", out.Class, pred.calls)
	}
}

func TestDispatchPermissionChecked(t *testing.T) {
	svc, _, pred, orgID, capID := testService(t)
	in := predictTool("privileged", ReadOnly)
	in.Permission = "manage:budget"
	createGranted(t, svc, orgID, capID, in)

	svc.SetPermissionChecker(fakeAuthz{allow: false})
	invoker := uuid.New()
	out, _ := svc.Dispatch(context.Background(), DispatchRequest{
		CapabilityID: capID, OrgID: orgID, ToolName: "privileged",
		Args: map[string]any{"amount": 1.0}, Invoker: &invoker,
	})
	if out.Class != OutcomePermissionDenied || pred.calls != 0 {
		t.Fatalf("class=%s calls=%d, want permission_denied/0", out.Class, pred.calls)
	}

	svc.SetPermissionChecker(fakeAuthz{allow: true})
	out, _ = svc.Dispatch(context.Background(), DispatchRequest{
		CapabilityID: capID, OrgID: orgID, ToolName: "privileged",
		Args: map[string]any{"amount": 1.0}, Invoker: &invoker,
	})
	if out.Class != OutcomeOK || pred.calls != 1 {
		t.Fatalf("class=%s calls=%d, want ok/1", out.Class, pred.calls)
	}
}

func TestDispatchBackingFailureIsObservation(t *testing.T) {
	svc, _, pred, orgID, capID := testService(t)
	createGranted(t, svc, orgID, capID, predictTool("lookup", ReadOnly))
	pred.err = domerr.New(domerr.CodeInternal, "runtime exploded")
	out, err := svc.Dispatch(context.Background(), DispatchRequest{
		CapabilityID: capID, OrgID: orgID, ToolName: "lookup",
		Args: map[string]any{"amount": 1.0},
	})
	if err != nil {
		t.Fatalf("a backing failure must be an outcome, not an error: %v", err)
	}
	if out.Class != OutcomeFailed || out.Class.IsViolation() {
		t.Fatalf("class=%s, want failed (non-violation)", out.Class)
	}
}

func TestDispatchDisabledToolRefused(t *testing.T) {
	svc, repo, pred, orgID, capID := testService(t)
	tool := createGranted(t, svc, orgID, capID, predictTool("lookup", ReadOnly))
	repo.tools[tool.ID].Status = StatusDisabled
	out, _ := svc.Dispatch(context.Background(), DispatchRequest{
		CapabilityID: capID, OrgID: orgID, ToolName: "lookup",
		Args: map[string]any{"amount": 1.0},
	})
	if out.Class != OutcomeNotAllowed || pred.calls != 0 {
		t.Fatalf("class=%s calls=%d, want not_allowed/0", out.Class, pred.calls)
	}
}

func TestGrantRefusesCrossOrgTool(t *testing.T) {
	repo := newFakeRepo()
	svc := NewService(repo)
	capOrg := uuid.New()
	svc.SetOrgResolver(staticOrgResolver{org: capOrg})
	otherOrg := uuid.New()
	tool, err := svc.Create(context.Background(), UpsertInput{
		OrgID: otherOrg, Name: "foreign", SideEffect: ReadOnly,
		Backing: BackingNative, BackingRef: map[string]any{"kind": NativeDatasetStats},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := svc.Grant(context.Background(), uuid.New(), tool.ID, nil); err == nil {
		t.Fatal("cross-org grant must be refused")
	} else if de := domerr.As(err); de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("cross-org grant must answer not-found, got %v", err)
	}
}

func TestRedactMasksCredentialKeys(t *testing.T) {
	out := Redact(map[string]any{
		"rows":    12,
		"api_key": "sk-live-123",
		"nested":  map[string]any{"password": "hunter2", "ok": "keep"},
	})
	if out["rows"] != 12 || out["api_key"] != "[redacted]" {
		t.Fatalf("redact top level: %v", out)
	}
	nested := out["nested"].(map[string]any)
	if nested["password"] != "[redacted]" || nested["ok"] != "keep" {
		t.Fatalf("redact nested: %v", nested)
	}
}
