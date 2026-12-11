package monitoring

import (
	"fmt"
	"strings"
	"testing"
)

// trainingCSV builds a CSV with a numeric column, a categorical column, a
// column nobody declared as an input, and a target.
func trainingCSV(rows int) string {
	var b strings.Builder
	b.WriteString("age,city,internal_note,churned\n")
	cities := []string{"jakarta", "bandung", "surabaya"}
	for i := 0; i < rows; i++ {
		label := "no"
		if i%4 == 0 {
			label = "yes"
		}
		fmt.Fprintf(&b, "%d,%s,note-%d,%s\n", i%100, cities[i%3], i, label)
	}
	return b.String()
}

func TestBuildBaseline_BinsDeclaredColumnsAndTarget(t *testing.T) {
	features, target, rows, err := buildBaseline(
		strings.NewReader(trainingCSV(120)), []string{"age", "city"}, "churned")
	if err != nil {
		t.Fatalf("buildBaseline: %v", err)
	}
	if rows != 120 {
		t.Errorf("rows = %d, want 120", rows)
	}
	if len(features) != 2 {
		t.Fatalf("features = %d, want 2", len(features))
	}
	// Column order follows the caller's list, not the CSV header, so the
	// stored baseline is stable across materializations.
	if features[0].Name != "age" || features[1].Name != "city" {
		t.Errorf("feature order = %q/%q, want age/city", features[0].Name, features[1].Name)
	}
	if features[0].Kind != KindNumeric {
		t.Errorf("age kind = %q, want numeric", features[0].Kind)
	}
	if features[1].Kind != KindCategorical {
		t.Errorf("city kind = %q, want categorical", features[1].Kind)
	}
	// A column the contract never declared must not be binned: it is never
	// sent at serving time, so it could only ever report as 100% missing.
	for _, f := range features {
		if f.Name == "internal_note" {
			t.Error("undeclared column internal_note was binned")
		}
	}
	if target == nil {
		t.Fatal("target baseline is nil")
	}
	if target.Name != "churned" || target.Kind != KindCategorical {
		t.Errorf("target = %q/%q, want churned/categorical", target.Name, target.Kind)
	}
}

// A capability may declare an input the training dataset never carried. That is
// not a reason to leave the deployment unmonitored — bin what exists.
func TestBuildBaseline_SkipsColumnsAbsentFromCSV(t *testing.T) {
	features, _, _, err := buildBaseline(
		strings.NewReader(trainingCSV(30)), []string{"age", "not_in_csv"}, "")
	if err != nil {
		t.Fatalf("buildBaseline: %v", err)
	}
	if len(features) != 1 || features[0].Name != "age" {
		t.Fatalf("features = %+v, want just age", features)
	}
}

// If none of the declared inputs exist in the training data there is nothing to
// compare, and silently producing an empty baseline would report "no drift"
// forever. Fail loudly instead.
func TestBuildBaseline_NoOverlapIsAnError(t *testing.T) {
	_, _, _, err := buildBaseline(
		strings.NewReader(trainingCSV(10)), []string{"nope", "also_nope"}, "")
	if err == nil {
		t.Fatal("expected an error when no declared input column exists in the training data")
	}
}

func TestBuildBaseline_NoTargetColumn(t *testing.T) {
	_, target, _, err := buildBaseline(strings.NewReader(trainingCSV(10)), []string{"age"}, "")
	if err != nil {
		t.Fatalf("buildBaseline: %v", err)
	}
	if target != nil {
		t.Errorf("target = %+v, want nil for an unsupervised capability", target)
	}
}

func TestBuildBaseline_CountsBlankCellsAsMissing(t *testing.T) {
	csv := "age,city\n1,jakarta\n,bandung\n3,\n"
	features, _, rows, err := buildBaseline(strings.NewReader(csv), []string{"age", "city"}, "")
	if err != nil {
		t.Fatalf("buildBaseline: %v", err)
	}
	if rows != 3 {
		t.Fatalf("rows = %d, want 3", rows)
	}
	for _, f := range features {
		idx := f.binIndex(BinMissing)
		if idx < 0 {
			t.Fatalf("%s has no __missing__ bin", f.Name)
		}
		if f.Bins[idx].Count != 1 {
			t.Errorf("%s missing count = %d, want 1", f.Name, f.Bins[idx].Count)
		}
	}
}

// A ragged row (fewer cells than the header) must not shift columns or panic;
// the short cell reads as missing.
func TestBuildBaseline_ToleratesRaggedRows(t *testing.T) {
	csv := "age,city\n1,jakarta\n2\n"
	features, _, rows, err := buildBaseline(strings.NewReader(csv), []string{"age", "city"}, "")
	if err != nil {
		t.Fatalf("buildBaseline: %v", err)
	}
	if rows != 2 {
		t.Fatalf("rows = %d, want 2", rows)
	}
	city := features[1]
	if got := city.Bins[city.binIndex(BinMissing)].Count; got != 1 {
		t.Errorf("city missing count = %d, want 1", got)
	}
}

// The training CSV writes "3"; a live JSON request sends 3 (float64 after
// jsonb). They have to land in the same categorical bin, or every integer
// category would read as an unseen value and report constant drift.
func TestBuildBaseline_IntegerCategoriesMatchJSONNumbers(t *testing.T) {
	var b strings.Builder
	b.WriteString("tier\n")
	for i := 0; i < 60; i++ {
		// Values 1..3, but one of them is non-numeric so the column is
		// inferred categorical rather than numeric.
		fmt.Fprintf(&b, "%d\n", i%3+1)
	}
	b.WriteString("premium\n")

	features, _, _, err := buildBaseline(strings.NewReader(b.String()), []string{"tier"}, "")
	if err != nil {
		t.Fatalf("buildBaseline: %v", err)
	}
	tier := features[0]
	if tier.Kind != KindCategorical {
		t.Fatalf("tier kind = %q, want categorical", tier.Kind)
	}
	other := tier.binIndex(BinOther)
	if got := tier.assign(float64(2)); got == other {
		t.Error("JSON number 2 landed in __other__; it should match the CSV category \"2\"")
	}
	if got := tier.assign("2"); got == other {
		t.Error(`string "2" landed in __other__`)
	}
}
