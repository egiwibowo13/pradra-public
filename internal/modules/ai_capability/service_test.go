package ai_capability

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

type fakeRepo struct {
	caps   map[uuid.UUID]*Capability
	byName map[string]uuid.UUID // key: solutionID+":"+name
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{caps: map[uuid.UUID]*Capability{}, byName: map[string]uuid.UUID{}}
}

func solKey(solID uuid.UUID, name string) string { return solID.String() + ":" + name }

func (f *fakeRepo) Create(ctx context.Context, in CreateInput) (*Capability, error) {
	if _, dup := f.byName[solKey(in.SolutionID, in.Name)]; dup {
		return nil, domerr.New(domerr.CodeConflict, "capability name already exists in this solution")
	}
	c := &Capability{
		ID: uuid.New(), SolutionID: in.SolutionID, Name: in.Name, Description: in.Description,
		Type: in.Type, InputSchema: in.InputSchema, OutputSchema: in.OutputSchema,
		Status: StatusDraft, Version: 1, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if c.InputSchema == nil {
		c.InputSchema = map[string]any{}
	}
	if c.OutputSchema == nil {
		c.OutputSchema = map[string]any{}
	}
	f.caps[c.ID] = c
	f.byName[solKey(in.SolutionID, in.Name)] = c.ID
	return c, nil
}

func (f *fakeRepo) GetByID(ctx context.Context, id uuid.UUID) (*Capability, error) {
	c, ok := f.caps[id]
	if !ok || c.DeletedAt != nil {
		return nil, domerr.New(domerr.CodeNotFound, "capability not found")
	}
	cp := *c
	return &cp, nil
}

func (f *fakeRepo) CountBySolution(ctx context.Context, solutionID uuid.UUID) (int, error) {
	n := 0
	for _, c := range f.caps {
		if c.DeletedAt == nil && c.SolutionID == solutionID {
			n++
		}
	}
	return n, nil
}

func (f *fakeRepo) ListBySolution(ctx context.Context, p ListParams) ([]*Capability, int, error) {
	var out []*Capability
	for _, c := range f.caps {
		if c.DeletedAt != nil || c.SolutionID != p.SolutionID {
			continue
		}
		cp := *c
		out = append(out, &cp)
	}
	return out, len(out), nil
}

func (f *fakeRepo) ListGenerativeByWorkspace(ctx context.Context, workspaceID uuid.UUID, page, pageSize int) ([]*Capability, int, error) {
	var out []*Capability
	for _, c := range f.caps {
		if c.DeletedAt != nil || !c.Type.IsGenerative() {
			continue
		}
		cp := *c
		out = append(out, &cp)
	}
	return out, len(out), nil
}

func (f *fakeRepo) Update(ctx context.Context, id uuid.UUID, in UpdateInput) (*Capability, error) {
	c, ok := f.caps[id]
	if !ok || c.DeletedAt != nil {
		return nil, domerr.New(domerr.CodeNotFound, "capability not found")
	}
	if in.Name != nil {
		c.Name = *in.Name
	}
	if in.Description != nil {
		c.Description = *in.Description
	}
	if in.InputSchema != nil {
		c.InputSchema = *in.InputSchema
	}
	if in.OutputSchema != nil {
		c.OutputSchema = *in.OutputSchema
	}
	if in.AcceptanceCriteria != nil {
		c.AcceptanceCriteria = *in.AcceptanceCriteria
	}
	cp := *c
	return &cp, nil
}

func (f *fakeRepo) UpdateStatus(ctx context.Context, id uuid.UUID, status Status) (*Capability, error) {
	c, ok := f.caps[id]
	if !ok || c.DeletedAt != nil {
		return nil, domerr.New(domerr.CodeNotFound, "capability not found")
	}
	c.Status = status
	cp := *c
	return &cp, nil
}

func (f *fakeRepo) Delete(ctx context.Context, id uuid.UUID) error {
	c, ok := f.caps[id]
	if !ok || c.DeletedAt != nil {
		return domerr.New(domerr.CodeNotFound, "capability not found")
	}
	now := time.Now()
	c.DeletedAt = &now
	return nil
}

func (f *fakeRepo) WorkspaceOf(ctx context.Context, id uuid.UUID) (uuid.UUID, error) {
	if _, ok := f.caps[id]; !ok {
		return uuid.UUID{}, domerr.New(domerr.CodeNotFound, "capability not found")
	}
	return uuid.UUID{}, nil
}

// stubSignal is a fixed-answer stage lookup used to exercise EffectiveStatus.
type stubSignal bool

func (s stubSignal) HasBoundModel(ctx context.Context, _ uuid.UUID) (bool, error) {
	return bool(s), nil
}
func (s stubSignal) HasRunningDeployment(ctx context.Context, _ uuid.UUID) (bool, error) {
	return bool(s), nil
}
func (s stubSignal) HasMonitoring(ctx context.Context, _ uuid.UUID) (bool, error) {
	return bool(s), nil
}

func TestEffectiveStatus(t *testing.T) {
	ctx := context.Background()
	withContract := &Capability{
		ID:           uuid.New(),
		Status:       StatusDraft,
		InputSchema:  map[string]any{"inputs": []any{map[string]any{"name": "age", "type": "number"}}},
		OutputSchema: map[string]any{"outputs": []any{map[string]any{"name": "risk", "type": "number"}}},
	}
	empty := &Capability{ID: uuid.New(), Status: StatusDraft, InputSchema: map[string]any{}}
	inputOnly := &Capability{
		ID:          uuid.New(),
		Status:      StatusDraft,
		InputSchema: map[string]any{"inputs": []any{map[string]any{"name": "age", "type": "number"}}},
	}

	// No contract, no signals → draft.
	if got := NewService(newFakeRepo()).EffectiveStatus(ctx, empty); got != StatusDraft {
		t.Fatalf("empty = %q, want draft", got)
	}
	// Input only (no output) is not yet configured → draft.
	if got := NewService(newFakeRepo()).EffectiveStatus(ctx, inputOnly); got != StatusDraft {
		t.Fatalf("input-only = %q, want draft", got)
	}
	// Full contract (input + output) → configured.
	if got := NewService(newFakeRepo()).EffectiveStatus(ctx, withContract); got != StatusConfigured {
		t.Fatalf("contract = %q, want configured", got)
	}
	// Bound model → trained.
	s := NewService(newFakeRepo())
	s.SetStageSignals(stubSignal(true), stubSignal(false), nil)
	if got := s.EffectiveStatus(ctx, withContract); got != StatusTrained {
		t.Fatalf("bound = %q, want trained", got)
	}
	// Running deployment → deployed (implies trained below it).
	s.SetStageSignals(stubSignal(true), stubSignal(true), nil)
	if got := s.EffectiveStatus(ctx, withContract); got != StatusDeployed {
		t.Fatalf("deployed = %q, want deployed", got)
	}
	// Monitoring → monitored.
	s.SetStageSignals(stubSignal(true), stubSignal(true), stubSignal(true))
	if got := s.EffectiveStatus(ctx, withContract); got != StatusMonitored {
		t.Fatalf("monitored = %q, want monitored", got)
	}
	// A stored retired decision overrides every signal.
	retired := &Capability{ID: uuid.New(), Status: StatusRetired, InputSchema: withContract.InputSchema}
	if got := s.EffectiveStatus(ctx, retired); got != StatusRetired {
		t.Fatalf("retired = %q, want retired", got)
	}
}

func TestTransitionRetireReinstate(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	c, err := svc.Create(ctx, CreateInput{SolutionID: uuid.New(), Name: "Cap", Type: TypeClassification})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	// Manually setting a derived stage is refused.
	if _, err := svc.Transition(ctx, c.ID, StatusTrained); err == nil {
		t.Fatal("expected error: derived stage cannot be set manually")
	}
	// Retire is a deliberate decision, allowed.
	got, err := svc.Transition(ctx, c.ID, StatusRetired)
	if err != nil || got.Status != StatusRetired {
		t.Fatalf("retire: status=%q err=%v", got.Status, err)
	}
	// Reinstate clears retired back to draft (stage re-derives on read).
	got, err = svc.Transition(ctx, c.ID, StatusDraft)
	if err != nil || got.Status != StatusDraft {
		t.Fatalf("reinstate: status=%q err=%v", got.Status, err)
	}
	// Reinstating a non-retired capability is refused.
	if _, err := svc.Transition(ctx, c.ID, StatusDraft); err == nil {
		t.Fatal("expected error: only a retired capability can be reinstated")
	}
}

func TestCreateValidation(t *testing.T) {
	ctx := context.Background()
	sol := uuid.New()
	svc := NewService(newFakeRepo())
	cases := []struct {
		name string
		in   CreateInput
	}{
		{"empty name", CreateInput{SolutionID: sol, Type: TypeClassification}},
		{"missing solution", CreateInput{Name: "Cap", Type: TypeClassification}},
		{"bad type", CreateInput{SolutionID: sol, Name: "Cap", Type: "bogus"}},
		{"bad input contract", CreateInput{SolutionID: sol, Name: "Cap", Type: TypeClassification,
			InputSchema: map[string]any{"inputs": "not-array"}}},
		{"input field missing type", CreateInput{SolutionID: sol, Name: "Cap", Type: TypeClassification,
			InputSchema: map[string]any{"inputs": []any{map[string]any{"name": "x"}}}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := svc.Create(ctx, c.in); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestCreateWithValidContract(t *testing.T) {
	ctx := context.Background()
	sol := uuid.New()
	svc := NewService(newFakeRepo())
	c, err := svc.Create(ctx, CreateInput{
		SolutionID: sol, Name: "Predictive Maintenance", Type: TypeClassification,
		InputSchema: map[string]any{"inputs": []any{
			map[string]any{"name": "age", "type": "number", "required": true},
		}},
		OutputSchema: map[string]any{"outputs": []any{
			map[string]any{"name": "failure_prob", "type": "number"},
		}},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if c.Status != StatusDraft {
		t.Errorf("status = %q, want draft", c.Status)
	}
	if c.InputSchema["inputs"] == nil {
		t.Error("input schema not stored")
	}
}

func TestCreateNameConflictPerSolution(t *testing.T) {
	ctx := context.Background()
	sol := uuid.New()
	svc := NewService(newFakeRepo())
	if _, err := svc.Create(ctx, CreateInput{SolutionID: sol, Name: "Cap", Type: TypeRegression}); err != nil {
		t.Fatal(err)
	}
	_, err := svc.Create(ctx, CreateInput{SolutionID: sol, Name: "Cap", Type: TypeRegression})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("expected conflict, got %v", err)
	}
	// same name in a different solution is allowed
	sol2 := uuid.New()
	if _, err := svc.Create(ctx, CreateInput{SolutionID: sol2, Name: "Cap", Type: TypeRegression}); err != nil {
		t.Fatalf("cross-solution same name should be allowed: %v", err)
	}
}

func TestListRequiresSolution(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	if _, _, err := svc.List(ctx, ListParams{Page: 1, PageSize: 10}); err == nil {
		t.Fatal("expected error when solution_id missing")
	}
}

func TestValidateContractEmpty(t *testing.T) {
	if err := ValidateContract(nil, "inputs"); err != nil {
		t.Errorf("nil contract should be valid: %v", err)
	}
	if err := ValidateContract(map[string]any{}, "inputs"); err != nil {
		t.Errorf("empty contract should be valid: %v", err)
	}
}

func TestUpdateAcceptanceCriteria(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	c, err := svc.Create(ctx, CreateInput{SolutionID: uuid.New(), Name: "Gate", Type: TypeClassification})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	crit := AcceptanceCriteria{Rules: []AcceptanceRule{{Metric: "accuracy", Operator: OpGTE, Threshold: 0.8}}}
	got, err := svc.Update(ctx, c.ID, UpdateInput{AcceptanceCriteria: &crit})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if len(got.AcceptanceCriteria.Rules) != 1 || got.AcceptanceCriteria.Rules[0].Metric != "accuracy" {
		t.Fatalf("criteria not stored: %+v", got.AcceptanceCriteria)
	}

	bad := AcceptanceCriteria{Rules: []AcceptanceRule{{Metric: "accuracy", Operator: "!=", Threshold: 0.8}}}
	if _, err := svc.Update(ctx, c.ID, UpdateInput{AcceptanceCriteria: &bad}); err == nil {
		t.Fatalf("invalid operator should be rejected")
	}
}
