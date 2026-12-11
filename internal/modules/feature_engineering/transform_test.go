package feature_engineering

import (
	"bytes"
	"encoding/csv"
	"strconv"
	"strings"
	"testing"
	"time"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// datasetCutoff stands in for the source dataset version's created_at: the
// instant materialization freezes reference_time to.
var datasetCutoff = time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)

const sourceCSV = `signup_date,temp_in,temp_out,plan
2024-01-01,20,15,pro
2024-07-01,30,10,free
`

func derivedFeatureSet(t *testing.T) *FeatureSet {
	t.Helper()
	return &FeatureSet{
		Features: []Feature{
			{Column: "plan", Name: "plan", Role: "categorical", Encoding: EncodingLabel},
			{Name: "customer_age_days", Role: "numerical", Transform: "days_since(reference_time, signup_date)"},
			{Name: "temp_delta", Role: "numerical", Transform: "temp_in - temp_out"},
		},
		TargetColumn: "",
	}
}

func readCSV(t *testing.T, s string) [][]string {
	t.Helper()
	recs, err := csv.NewReader(strings.NewReader(s)).ReadAll()
	if err != nil {
		t.Fatalf("read output csv: %v", err)
	}
	return recs
}

func TestMaterializeCSVComputesDerivedFeatures(t *testing.T) {
	fs := derivedFeatureSet(t)
	var out bytes.Buffer
	rows, err := materializeCSV(fs, strings.NewReader(sourceCSV), &out, datasetCutoff)
	if err != nil {
		t.Fatalf("materializeCSV: %v", err)
	}
	if rows != 2 {
		t.Fatalf("rows = %d, want 2", rows)
	}
	recs := readCSV(t, out.String())

	wantHeader := []string{"plan", "customer_age_days", "temp_delta"}
	if strings.Join(recs[0], ",") != strings.Join(wantHeader, ",") {
		t.Fatalf("header = %v, want %v", recs[0], wantHeader)
	}
	// 2024-01-01 -> 2025-01-01 is 366 days (2024 is a leap year).
	if recs[1][1] != "366" {
		t.Errorf("row 1 customer_age_days = %q, want 366", recs[1][1])
	}
	if recs[1][2] != "5" {
		t.Errorf("row 1 temp_delta = %q, want 5", recs[1][2])
	}
	if recs[2][2] != "20" {
		t.Errorf("row 2 temp_delta = %q, want 20", recs[2][2])
	}
}

// A feature set written before P-088 has no transform on any entry: it must
// materialize exactly as it did before, with no migration and no new columns.
func TestMaterializeCSVWithoutTransformsIsUnchanged(t *testing.T) {
	fs := &FeatureSet{
		Features: []Feature{
			{Column: "temp_in", Role: "numerical"},
			{Column: "plan", Role: "categorical"},
		},
		TargetColumn: "temp_out",
	}
	var out bytes.Buffer
	rows, err := materializeCSV(fs, strings.NewReader(sourceCSV), &out, time.Time{})
	if err != nil {
		t.Fatalf("materializeCSV: %v", err)
	}
	if rows != 2 {
		t.Fatalf("rows = %d, want 2", rows)
	}
	want := "temp_in,plan,temp_out\n20,0,15\n30,1,10\n"
	if out.String() != want {
		t.Errorf("output = %q, want %q", out.String(), want)
	}
}

// The correctness risk this plan exists to prevent: the same expression must
// produce a training-time value pinned to the dataset cut-off and a serving-
// time value that ages with the request. Materialize freezes; serving does not.
func TestReferenceTimeMaterializeVersusServing(t *testing.T) {
	fs := derivedFeatureSet(t)

	var out bytes.Buffer
	if _, err := materializeCSV(fs, strings.NewReader(sourceCSV), &out, datasetCutoff); err != nil {
		t.Fatalf("materializeCSV: %v", err)
	}
	trained := readCSV(t, out.String())[1][1]

	// Serving the same row a year after the dataset was cut must yield an
	// older customer, not the frozen training value.
	program, err := CompileProgram(fs, datasetCutoff)
	if err != nil {
		t.Fatalf("CompileProgram: %v", err)
	}
	requestTime := datasetCutoff.AddDate(1, 0, 0)
	row := map[string]string{"signup_date": "2024-01-01", "temp_in": "20", "temp_out": "15"}

	var served string
	for _, tf := range program.Features {
		if tf.Name != "customer_age_days" {
			continue
		}
		served, err = evalTransform(tf, row, requestTime)
		if err != nil {
			t.Fatalf("evalTransform: %v", err)
		}
	}
	if served == "" {
		t.Fatal("customer_age_days not present in the compiled program")
	}
	if served == trained {
		t.Fatalf("serving value %q equals the frozen training value: reference_time did not advance", served)
	}
	trainedF, _ := strconv.ParseFloat(trained, 64)
	servedF, _ := strconv.ParseFloat(served, 64)
	if want := trainedF + 365; servedF != want {
		t.Errorf("served customer_age_days = %v, want %v", servedF, want)
	}

	// The frozen reference_time is recorded on the program for auditability.
	if program.ReferenceTime == nil || !program.ReferenceTime.Equal(datasetCutoff) {
		t.Errorf("program.ReferenceTime = %v, want %v", program.ReferenceTime, datasetCutoff)
	}
}

func TestEvalTransformNullPolicy(t *testing.T) {
	nullable := TransformFeature{
		Name:     "age",
		Expr:     mustParse(t, "days_since(reference_time, signup_date)"),
		Nullable: true,
	}
	filled := TransformFeature{
		Name:      "age",
		Expr:      mustParse(t, "days_since(reference_time, signup_date)"),
		FillValue: "0",
	}
	empty := map[string]string{"signup_date": ""}

	got, err := evalTransform(nullable, empty, datasetCutoff)
	if err != nil || got != "" {
		t.Errorf("nullable null = (%q, %v), want empty cell", got, err)
	}
	got, err = evalTransform(filled, empty, datasetCutoff)
	if err != nil || got != "0" {
		t.Errorf("non-nullable null = (%q, %v), want fill value 0", got, err)
	}
	// A genuinely broken expression must fail loudly rather than fill a whole
	// column with the fill value and let the model learn from it.
	broken := TransformFeature{Name: "age", Expr: mustParse(t, "temp_in / temp_out"), FillValue: "0"}
	if _, err := evalTransform(broken, map[string]string{"temp_in": "1", "temp_out": "0"}, datasetCutoff); err == nil {
		t.Error("division by zero was absorbed by the fill value, want an error")
	}
}

func TestMaterializeCSVRejectsUnknownTransformColumn(t *testing.T) {
	fs := &FeatureSet{
		Features: []Feature{{Name: "x", Role: "numerical", Transform: "nonexistent + temp_in"}},
	}
	var out bytes.Buffer
	_, err := materializeCSV(fs, strings.NewReader(sourceCSV), &out, datasetCutoff)
	if err == nil || !strings.Contains(err.Error(), "nonexistent") {
		t.Fatalf("error = %v, want a complaint about the unknown column", err)
	}
}

func TestCompileProgramEmptyWithoutTransforms(t *testing.T) {
	fs := &FeatureSet{Features: []Feature{{Column: "temp_in", Role: "numerical"}}}
	p, err := CompileProgram(fs, datasetCutoff)
	if err != nil {
		t.Fatal(err)
	}
	if !p.IsEmpty() {
		t.Error("program is not empty for a feature set with no transforms")
	}
	m, err := p.Map()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := m["features"]; !ok {
		t.Error("serialized program is missing the features key")
	}
}

// The deployment cross-check (P-089) reads the program back out of jsonb, so
// the round-trip and the column accounting have to hold.
func TestDecodeProgramRoundTrip(t *testing.T) {
	fs := derivedFeatureSet(t)
	prog, err := CompileProgram(fs, datasetCutoff)
	if err != nil {
		t.Fatal(err)
	}
	m, err := prog.Map()
	if err != nil {
		t.Fatal(err)
	}
	back, err := DecodeProgram(m)
	if err != nil {
		t.Fatalf("DecodeProgram: %v", err)
	}
	if len(back.Features) != 2 {
		t.Fatalf("features = %d, want 2", len(back.Features))
	}
	row := map[string]string{"signup_date": "2024-01-01", "temp_in": "20", "temp_out": "15"}
	got, err := EvalNode(back.Features[0].Expr, row, datasetCutoff)
	if err != nil || got != 366 {
		t.Errorf("decoded expr eval = (%v, %v), want 366", got, err)
	}
}

func TestDecodeProgramEmpty(t *testing.T) {
	for _, m := range []map[string]any{nil, {}} {
		p, err := DecodeProgram(m)
		if err != nil {
			t.Fatalf("DecodeProgram(%v): %v", m, err)
		}
		if !p.IsEmpty() {
			t.Errorf("DecodeProgram(%v) is not empty", m)
		}
		if cols := p.Columns(); len(cols) != 0 {
			t.Errorf("Columns = %v, want none", cols)
		}
	}
}

func TestProgramColumnsAndRequirements(t *testing.T) {
	fs := &FeatureSet{Features: []Feature{
		{Name: "age_days", Role: "numerical", Transform: "days_since(reference_time, signup_date)", Nullable: true},
		{Name: "age_months", Role: "numerical", Transform: "months_since(reference_time, signup_date)"},
		{Name: "temp_delta", Role: "numerical", Transform: "temp_in - temp_out", Nullable: true},
	}}
	prog, err := CompileProgram(fs, datasetCutoff)
	if err != nil {
		t.Fatal(err)
	}

	want := []string{"signup_date", "temp_in", "temp_out"}
	got := prog.Columns()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("Columns = %v, want %v (first-seen order, deduplicated)", got, want)
	}

	req := prog.ColumnRequirements()
	// signup_date feeds a nullable AND a non-nullable feature: the strict
	// reader wins, otherwise omitting it silently fills age_months.
	if !req["signup_date"] {
		t.Error("signup_date should be required: a non-nullable feature reads it")
	}
	if req["temp_in"] || req["temp_out"] {
		t.Error("temp_in/temp_out feed only a nullable feature and may be optional")
	}
}

func TestValidateFeaturesTransformRules(t *testing.T) {
	cases := []struct {
		name      string
		features  []Feature
		wantField string
	}{
		{
			name:      "derived feature needs a name",
			features:  []Feature{{Role: "numerical", Transform: "a + b"}},
			wantField: "features[0].name",
		},
		{
			name:      "derived feature must not map a column",
			features:  []Feature{{Column: "a", Name: "x", Role: "numerical", Transform: "a + b"}},
			wantField: "features[0].column",
		},
		{
			name:      "derived feature must be numerical",
			features:  []Feature{{Name: "x", Role: "categorical", Transform: "a + b"}},
			wantField: "features[0].role",
		},
		{
			name:      "expression outside the whitelist",
			features:  []Feature{{Name: "x", Role: "numerical", Transform: "exec(a)"}},
			wantField: "features[0].transform",
		},
		{
			name:      "mapped feature still needs a column",
			features:  []Feature{{Name: "x", Role: "numerical"}},
			wantField: "features[0].column",
		},
		{
			name: "duplicate output name",
			features: []Feature{
				{Column: "temp_in", Name: "x", Role: "numerical"},
				{Name: "x", Role: "numerical", Transform: "temp_in - temp_out"},
			},
			wantField: "features[1].name",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			details := validateFeatures(tc.features, "")
			if len(details) == 0 {
				t.Fatalf("validateFeatures accepted %+v", tc.features)
			}
			found := false
			for _, d := range details {
				if d.Field == tc.wantField {
					found = true
				}
			}
			if !found {
				t.Errorf("details = %+v, want a detail for field %q", details, tc.wantField)
			}
		})
	}
}

func TestValidateFeaturesAcceptsLegacyAndDerived(t *testing.T) {
	features := []Feature{
		{Column: "temp_in", Role: "numerical"},
		{Name: "temp_delta", Role: "numerical", Transform: "temp_in - temp_out"},
	}
	if err := ValidateFeatures(features, "target"); err != nil {
		t.Fatalf("ValidateFeatures = %v, want nil", err)
	}
}

func TestValidateTransformColumns(t *testing.T) {
	schema := map[string]bool{"temp_in": true, "temp_out": true, "label": true}
	features := []Feature{
		{Name: "ok", Role: "numerical", Transform: "temp_in - temp_out"},
		{Name: "unknown_col", Role: "numerical", Transform: "temp_in - ghost"},
		{Name: "leaky", Role: "numerical", Transform: "temp_in - label"},
	}
	details := ValidateTransformColumns(features, "label", schema)
	if len(details) != 2 {
		t.Fatalf("details = %+v, want exactly 2", details)
	}
	assertDetail(t, details, "features[1].transform", "ghost")
	assertDetail(t, details, "features[2].transform", "leakage")
}

func assertDetail(t *testing.T, details []domerr.Detail, field, substr string) {
	t.Helper()
	for _, d := range details {
		if d.Field == field && strings.Contains(d.Issue, substr) {
			return
		}
	}
	t.Errorf("details = %+v, want field %q mentioning %q", details, field, substr)
}
