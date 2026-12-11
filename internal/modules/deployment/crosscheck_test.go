package deployment

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	"github.com/aiforge/aiforge/internal/modules/feature_engineering"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// fakeCaps returns a fixed capability for any id.
type fakeCaps struct {
	cap *ai_capability.Capability
	err error
}

func (f *fakeCaps) Get(ctx context.Context, id uuid.UUID) (*ai_capability.Capability, error) {
	if f.err != nil {
		return nil, f.err
	}
	c := *f.cap
	c.ID = id
	return &c, nil
}

// fakeFeatureSets returns a fixed transform program for any feature set version.
type fakeFeatureSets struct {
	program map[string]any
	err     error
}

func (f *fakeFeatureSets) TransformProgram(ctx context.Context, id uuid.UUID) (map[string]any, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.program, nil
}

// programFor compiles a real feature set into the stored program shape, so the
// gate is exercised against the same bytes P-088 writes to the database.
func programFor(t *testing.T, features ...feature_engineering.Feature) map[string]any {
	t.Helper()
	prog, err := feature_engineering.CompileProgram(&feature_engineering.FeatureSet{Features: features}, time.Time{})
	if err != nil {
		t.Fatalf("CompileProgram: %v", err)
	}
	m, err := prog.Map()
	if err != nil {
		t.Fatalf("program.Map: %v", err)
	}
	return m
}

func ageDaysFeature(nullable bool) feature_engineering.Feature {
	return feature_engineering.Feature{
		Name:      "customer_age_days",
		Role:      "numerical",
		Transform: "days_since(reference_time, signup_date)",
		Nullable:  nullable,
	}
}

func capWithInputs(fields ...map[string]any) *ai_capability.Capability {
	raw := make([]any, 0, len(fields))
	for _, f := range fields {
		raw = append(raw, f)
	}
	return &ai_capability.Capability{InputSchema: map[string]any{"inputs": raw}}
}

// newGatedSvc wires a service whose model points at a feature set version.
func newGatedSvc(t *testing.T, prov Provisioner, program map[string]any, cap *ai_capability.Capability) (*Service, *fakeRepo, uuid.UUID) {
	t.Helper()
	repo := newFakeRepo()
	m := prodModel()
	m.FeatureSetVersionID = uuid.New()
	svc := newSvc(t, repo, prov, &fakeModels{model: m})
	svc.SetCapabilitySource(&fakeCaps{cap: cap})
	svc.SetFeatureSetVersionSource(&fakeFeatureSets{program: program})
	return svc, repo, m.ID
}

// The hole this gate exists to close: signup_date is never declared, so a
// prediction would leave it null and the derived feature would fall back to
// its fill value, silently.
func TestCrossCheck_UndeclaredSourceColumnBlocksStart(t *testing.T) {
	prov := &fakeProvisioner{}
	svc, repo, modelID := newGatedSvc(t, prov,
		programFor(t, ageDaysFeature(false)),
		capWithInputs(map[string]any{"name": "age", "type": "number", "required": true}))

	d, err := svc.Create(context.Background(), CreateInput{CapabilityID: uuid.New(), ModelVersionID: modelID})
	if err == nil {
		t.Fatal("Create succeeded, want the cross-check to block it")
	}
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeInvalidInput {
		t.Fatalf("err = %v, want invalid input", err)
	}
	if len(de.Details) != 1 || !strings.Contains(de.Details[0].Issue, "signup_date") {
		t.Fatalf("details = %+v, want one naming signup_date", de.Details)
	}
	if prov.started != 0 {
		t.Error("provisioner started despite a contract that can never be satisfied")
	}
	if d != nil {
		t.Errorf("deployment returned = %+v, want nil", d)
	}
	// The record is left failed, not running.
	if len(repo.items) != 1 {
		t.Fatalf("deployment records = %d, want the failed record to be persisted", len(repo.items))
	}
	for _, rec := range repo.items {
		if rec.Status != StatusFailed {
			t.Errorf("status = %q, want failed", rec.Status)
		}
	}
}

func TestCrossCheck_DeclaredSourceColumnStarts(t *testing.T) {
	prov := &fakeProvisioner{}
	svc, _, modelID := newGatedSvc(t, prov,
		programFor(t, ageDaysFeature(false)),
		capWithInputs(map[string]any{"name": "signup_date", "type": "date", "required": true}))

	d, err := svc.Create(context.Background(), CreateInput{CapabilityID: uuid.New(), ModelVersionID: modelID})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if d.Status != StatusRunning {
		t.Errorf("status = %q, want running", d.Status)
	}
	if prov.started != 1 {
		t.Errorf("provisioner started %d times, want 1", prov.started)
	}
}

// A source column feeding a non-nullable derived feature must be required:
// omitting it walks into the same silent fill-value fallback.
func TestCrossCheck_OptionalColumnForNonNullableFeatureBlocks(t *testing.T) {
	svc, _, modelID := newGatedSvc(t, &fakeProvisioner{},
		programFor(t, ageDaysFeature(false)),
		capWithInputs(map[string]any{"name": "signup_date", "type": "date", "required": false}))

	_, err := svc.Create(context.Background(), CreateInput{CapabilityID: uuid.New(), ModelVersionID: modelID})
	de := domerr.As(err)
	if de == nil {
		t.Fatalf("err = %v, want a domain error", err)
	}
	if len(de.Details) != 1 || de.Details[0].Field != "input_schema.inputs.signup_date" {
		t.Fatalf("details = %+v", de.Details)
	}
	if !strings.Contains(de.Details[0].Issue, "required") {
		t.Errorf("issue = %q", de.Details[0].Issue)
	}
}

// A nullable derived feature has an intended null path, so its source column
// may be optional.
func TestCrossCheck_NullableFeatureAllowsOptionalColumn(t *testing.T) {
	svc, _, modelID := newGatedSvc(t, &fakeProvisioner{},
		programFor(t, ageDaysFeature(true)),
		capWithInputs(map[string]any{"name": "signup_date", "type": "date", "required": false}))

	d, err := svc.Create(context.Background(), CreateInput{CapabilityID: uuid.New(), ModelVersionID: modelID})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if d.Status != StatusRunning {
		t.Errorf("status = %q, want running", d.Status)
	}
}

// A column read by both a nullable and a non-nullable feature is required:
// the strictest reader wins.
func TestCrossCheck_StrictestReaderWins(t *testing.T) {
	nullableAge := ageDaysFeature(true)
	strictAge := feature_engineering.Feature{
		Name: "customer_age_months", Role: "numerical",
		Transform: "months_since(reference_time, signup_date)", Nullable: false,
	}
	svc, _, modelID := newGatedSvc(t, &fakeProvisioner{},
		programFor(t, nullableAge, strictAge),
		capWithInputs(map[string]any{"name": "signup_date", "type": "date", "required": false}))

	if _, err := svc.Create(context.Background(), CreateInput{CapabilityID: uuid.New(), ModelVersionID: modelID}); err == nil {
		t.Fatal("optional column accepted although a non-nullable feature reads it")
	}
}

// Feature sets with no derived features are untouched by the gate — this is
// every capability that existed before P-088.
func TestCrossCheck_NoTransformProgramIsSkipped(t *testing.T) {
	prov := &fakeProvisioner{}
	svc, _, modelID := newGatedSvc(t, prov, map[string]any{},
		capWithInputs(map[string]any{"name": "age", "type": "number", "required": true}))

	d, err := svc.Create(context.Background(), CreateInput{CapabilityID: uuid.New(), ModelVersionID: modelID})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if d.Status != StatusRunning || prov.started != 1 {
		t.Errorf("status = %q, started = %d", d.Status, prov.started)
	}
}

// A model with no feature set version (and a service with no feature set
// source wired) must deploy exactly as before.
func TestCrossCheck_SkippedWhenUnwired(t *testing.T) {
	repo := newFakeRepo()
	prov := &fakeProvisioner{}
	m := prodModel() // FeatureSetVersionID is the zero uuid
	svc := newSvc(t, repo, prov, &fakeModels{model: m})

	d, err := svc.Create(context.Background(), CreateInput{CapabilityID: uuid.New(), ModelVersionID: m.ID})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if d.Status != StatusRunning {
		t.Errorf("status = %q, want running", d.Status)
	}
}

// Restarting a stopped deployment goes through start() too, so the gate
// applies there as well.
func TestCrossCheck_AppliesOnRestart(t *testing.T) {
	prov := &fakeProvisioner{}
	svc, _, modelID := newGatedSvc(t, prov,
		programFor(t, ageDaysFeature(false)),
		capWithInputs(map[string]any{"name": "signup_date", "type": "date", "required": true}))

	d, err := svc.Create(context.Background(), CreateInput{CapabilityID: uuid.New(), ModelVersionID: modelID})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if _, err := svc.Stop(context.Background(), d.ID); err != nil {
		t.Fatalf("Stop: %v", err)
	}

	// The contract regresses while the deployment is stopped.
	svc.SetCapabilitySource(&fakeCaps{cap: capWithInputs(
		map[string]any{"name": "age", "type": "number", "required": true})})

	if _, err := svc.Start(context.Background(), d.ID); err == nil {
		t.Fatal("Start succeeded with a contract that no longer declares signup_date")
	}
	got, err := svc.Get(context.Background(), d.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Status != StatusFailed {
		t.Errorf("status = %q, want failed", got.Status)
	}
}
