package onboarding

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	fe "github.com/aiforge/aiforge/internal/modules/feature_engineering"
)

// --- fake ports ---------------------------------------------------------

type fakeSolutions struct {
	created []string
}

func (f *fakeSolutions) CreateSample(_ context.Context, _ uuid.UUID, name, _, _ string, _ uuid.UUID) (uuid.UUID, error) {
	f.created = append(f.created, name)
	return uuid.New(), nil
}

type fakeCapabilities struct{ created []string }

func (f *fakeCapabilities) CreateSample(_ context.Context, _ uuid.UUID, name, _, _ string, _, _ map[string]any, _ []AcceptanceRule) (uuid.UUID, error) {
	f.created = append(f.created, name)
	return uuid.New(), nil
}

type fakeDatasets struct {
	created  []string
	failName string // fail IngestSample when name matches
}

func (f *fakeDatasets) IngestSample(_ context.Context, _ uuid.UUID, name, _, _ string, _ []byte, _ uuid.UUID) (uuid.UUID, uuid.UUID, error) {
	if name == f.failName {
		return uuid.UUID{}, uuid.UUID{}, errors.New("boom")
	}
	f.created = append(f.created, name)
	return uuid.New(), uuid.New(), nil
}

type fakeFeatureSets struct{ created []string }

func (f *fakeFeatureSets) CreateAndMaterialize(_ context.Context, _, _ uuid.UUID, name, _ string, _ []FeatureSpec, _, _ string, _ uuid.UUID) (uuid.UUID, uuid.UUID, error) {
	f.created = append(f.created, name)
	return uuid.New(), uuid.New(), nil
}

func newSeeder(sol *fakeSolutions, cap *fakeCapabilities, ds *fakeDatasets, fs *fakeFeatureSets) *Seeder {
	return NewSeeder(sol, cap, ds, fs)
}

// --- tests --------------------------------------------------------------

func TestSeedTemplateCreatesOne(t *testing.T) {
	sol, cap, ds, fs := &fakeSolutions{}, &fakeCapabilities{}, &fakeDatasets{}, &fakeFeatureSets{}
	res, err := newSeeder(sol, cap, ds, fs).SeedTemplate(context.Background(), uuid.New(), uuid.New(), KeyCustomerIntelligence)
	if err != nil {
		t.Fatalf("SeedTemplate: %v", err)
	}
	// Exactly one of each resource is created (the chosen template only).
	if len(sol.created) != 1 || len(cap.created) != 1 || len(ds.created) != 1 || len(fs.created) != 1 {
		t.Fatalf("created counts = sol %d, cap %d, ds %d, fs %d; want 1 each",
			len(sol.created), len(cap.created), len(ds.created), len(fs.created))
	}
	// The result carries every id, so the caller can deep-link the checklist.
	if res.SolutionID == (uuid.UUID{}) || res.CapabilityID == (uuid.UUID{}) ||
		res.DatasetID == (uuid.UUID{}) || res.FeatureSetID == (uuid.UUID{}) {
		t.Fatalf("SeedResult missing an id: %+v", res)
	}
}

func TestSeedTemplateUnknownKey(t *testing.T) {
	sol, cap, ds, fs := &fakeSolutions{}, &fakeCapabilities{}, &fakeDatasets{}, &fakeFeatureSets{}
	if _, err := newSeeder(sol, cap, ds, fs).SeedTemplate(context.Background(), uuid.New(), uuid.New(), "nope"); err == nil {
		t.Fatal("expected error for unknown template key")
	}
	if len(sol.created)+len(cap.created)+len(ds.created)+len(fs.created) != 0 {
		t.Fatalf("expected no creation for an unknown key")
	}
}

func TestSeedTemplateFailurePropagates(t *testing.T) {
	// Dataset ingest fails; SeedTemplate returns the error (and a zero result), so
	// the caller does NOT persist a half-finished template — a retry re-seeds.
	tp, _ := TemplateByKey(KeyAssetIntelligence)
	sol, cap := &fakeSolutions{}, &fakeCapabilities{}
	ds := &fakeDatasets{failName: tp.DatasetName}
	fs := &fakeFeatureSets{}
	res, err := newSeeder(sol, cap, ds, fs).SeedTemplate(context.Background(), uuid.New(), uuid.New(), KeyAssetIntelligence)
	if err == nil {
		t.Fatal("expected error when dataset ingest fails")
	}
	if len(ds.created) != 0 || len(fs.created) != 0 {
		t.Fatalf("ds %d fs %d; want 0 each (ingest failed before them)", len(ds.created), len(fs.created))
	}
	if res != (SeedResult{}) {
		t.Fatalf("expected zero result on failure, got %+v", res)
	}
}

// TestTemplateContractsValid asserts each template's capability contract passes
// the real ai_capability validators and its acceptance criteria are well-formed
// and reference metric names the evaluation report actually emits.
func TestTemplateContractsValid(t *testing.T) {
	emittedMetrics := map[string]bool{"accuracy": true, "r2": true, "rmse": true, "mae": true, "f1": true, "precision": true, "recall": true}
	for _, tp := range Templates() {
		t.Run(tp.SolutionName, func(t *testing.T) {
			if !ai_capability.Type(tp.CapabilityType).Valid() {
				t.Fatalf("invalid capability type %q", tp.CapabilityType)
			}
			if d := ai_capability.ValidateInputTypes(tp.InputSchema); len(d) > 0 {
				t.Fatalf("input types invalid: %+v", d)
			}
			if err := ai_capability.ValidateContract(tp.InputSchema, "inputs"); err != nil {
				t.Fatalf("input contract: %v", err)
			}
			if err := ai_capability.ValidateContract(tp.OutputSchema, "outputs"); err != nil {
				t.Fatalf("output contract: %v", err)
			}
			ac := ai_capability.AcceptanceCriteria{}
			for _, r := range tp.AcceptanceCriteria {
				ac.Rules = append(ac.Rules, ai_capability.AcceptanceRule{
					Metric: r.Metric, Operator: ai_capability.AcceptanceOperator(r.Operator), Threshold: r.Threshold,
				})
			}
			if err := ac.Validate(); err != nil {
				t.Fatalf("acceptance criteria: %v", err)
			}
			for _, r := range tp.AcceptanceCriteria {
				if !emittedMetrics[r.Metric] {
					t.Fatalf("acceptance metric %q is not emitted by the evaluator — gate would never pass", r.Metric)
				}
			}
		})
	}
}

// TestTemplateFeatureSetsMaterializable proves each template's feature set is
// valid against the feature_engineering validators using the actual embedded
// CSV header as the dataset schema: mapped columns, transform source columns,
// and the target column must all exist, and no leakage.
func TestTemplateFeatureSetsMaterializable(t *testing.T) {
	for _, tp := range Templates() {
		t.Run(tp.SolutionName, func(t *testing.T) {
			header := csvHeader(t, tp)
			schemaSet := map[string]bool{}
			for _, h := range header {
				schemaSet[h] = true
			}
			feats := make([]fe.Feature, len(tp.Features))
			for i, f := range tp.Features {
				feats[i] = fe.Feature{
					Column: f.Column, Name: f.Name, Role: f.Role,
					Encoding: fe.Encoding(f.Encoding), Scaling: fe.Scaling(f.Scaling),
					Nullable: f.Nullable, FillValue: f.FillValue, Transform: f.Transform,
				}
			}
			if err := fe.ValidateFeatures(feats, tp.TargetColumn); err != nil {
				t.Fatalf("ValidateFeatures: %v", err)
			}
			if d := fe.ValidateTransformColumns(feats, tp.TargetColumn, schemaSet); len(d) > 0 {
				t.Fatalf("transform columns not in dataset: %+v", d)
			}
			// Every mapped feature column and the target must exist in the CSV.
			for _, f := range tp.Features {
				if f.Column != "" && !schemaSet[f.Column] {
					t.Fatalf("mapped column %q missing from CSV header", f.Column)
				}
			}
			if !schemaSet[tp.TargetColumn] {
				t.Fatalf("target column %q missing from CSV header", tp.TargetColumn)
			}
			// Every required input-contract field must be a real CSV column too,
			// so serving a real row matches training.
			for _, f := range ai_capability.InputFields(tp.InputSchema) {
				if !schemaSet[f.Name] {
					t.Fatalf("input field %q not present in CSV header", f.Name)
				}
			}
		})
	}
}

func csvHeader(t *testing.T, tp Template) []string {
	t.Helper()
	b, err := tp.CSV()
	if err != nil {
		t.Fatalf("CSV(): %v", err)
	}
	rec, err := csv.NewReader(bytes.NewReader(b)).Read()
	if err != nil {
		t.Fatalf("read header: %v", err)
	}
	return rec
}
