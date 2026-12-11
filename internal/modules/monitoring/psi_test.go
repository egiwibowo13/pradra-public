package monitoring

import (
	"encoding/json"
	"math"
	"testing"
)

// numericValues builds a deterministic ascending sample.
func numericValues(n int) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = float64(i)
	}
	return out
}

func anySlice[T any](in []T) []any {
	out := make([]any, len(in))
	for i, v := range in {
		out[i] = v
	}
	return out
}

func TestBuildNumericBaseline_QuantileBinsAndMissing(t *testing.T) {
	cb := buildNumericBaseline("age", numericValues(100), 5)

	if cb.Kind != KindNumeric {
		t.Fatalf("kind = %q, want %q", cb.Kind, KindNumeric)
	}
	// 10 quantile bins + the __missing__ bin.
	if len(cb.Bins) != numericBins+1 {
		t.Fatalf("bins = %d, want %d", len(cb.Bins), numericBins+1)
	}
	if cb.Total != 105 {
		t.Fatalf("total = %d, want 105 (100 values + 5 missing)", cb.Total)
	}
	// Outer edges are unbounded so out-of-range serving values still land.
	if cb.Bins[0].Lower != nil {
		t.Error("first bin should have an unbounded lower edge")
	}
	if cb.Bins[numericBins-1].Upper != nil {
		t.Error("last numeric bin should have an unbounded upper edge")
	}
	last := cb.Bins[len(cb.Bins)-1]
	if last.Label != BinMissing || last.Count != 5 {
		t.Errorf("missing bin = %+v, want label %q count 5", last, BinMissing)
	}

	var counted int64
	for _, b := range cb.Bins {
		counted += b.Count
	}
	if counted != cb.Total {
		t.Errorf("bin counts sum to %d, want %d", counted, cb.Total)
	}
}

// A constant column must collapse to a single interval bin rather than
// producing ten identical edges — otherwise the binning itself invents drift.
func TestBuildNumericBaseline_ConstantColumnCollapses(t *testing.T) {
	vals := make([]float64, 50)
	for i := range vals {
		vals[i] = 7
	}
	cb := buildNumericBaseline("const", vals, 0)

	if len(cb.Bins) != 2 { // one unbounded interval + __missing__
		t.Fatalf("bins = %d, want 2", len(cb.Bins))
	}
	psi, _ := cb.scores(anySlice(vals))
	if psi != 0 {
		t.Errorf("psi of identical distribution = %v, want 0", psi)
	}
}

// The baseline must survive a jsonb round trip. ±Inf edges would make this
// fail — the bounds are nullable pointers precisely so it does not.
func TestBaseline_JSONRoundTrip(t *testing.T) {
	cb := buildNumericBaseline("age", numericValues(100), 3)
	raw, err := json.Marshal(cb)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var back ColumnBaseline
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(back.Bins) != len(cb.Bins) || back.Total != cb.Total {
		t.Fatalf("round trip lost bins: got %d/%d, want %d/%d",
			len(back.Bins), back.Total, len(cb.Bins), cb.Total)
	}
	if back.Bins[0].Lower != nil {
		t.Error("unbounded lower edge did not survive the round trip")
	}
}

func TestScores_IdenticalDistributionIsZero(t *testing.T) {
	vals := numericValues(200)
	cb := buildNumericBaseline("x", vals, 0)

	psi, kl := cb.scores(anySlice(vals))
	if psi > 1e-6 {
		t.Errorf("psi = %v, want ~0 for an identical distribution", psi)
	}
	if math.Abs(kl) > 1e-6 {
		t.Errorf("kl = %v, want ~0 for an identical distribution", kl)
	}
}

// A hard shift out of the training range must produce a large, finite score —
// finite because the epsilon floor keeps ln(a/e) from diverging on empty bins.
func TestScores_ShiftedDistributionIsLargeAndFinite(t *testing.T) {
	cb := buildNumericBaseline("x", numericValues(200), 0)

	shifted := make([]any, 200)
	for i := range shifted {
		shifted[i] = float64(10_000 + i)
	}
	psi, _ := cb.scores(shifted)
	if math.IsInf(psi, 0) || math.IsNaN(psi) {
		t.Fatalf("psi = %v, want a finite score", psi)
	}
	if psi <= 0.2 {
		t.Errorf("psi = %v, want > 0.2 (high severity) for a fully shifted distribution", psi)
	}
	if severityFor(psi) != SeverityHigh {
		t.Errorf("severity = %q, want high", severityFor(psi))
	}
}

// PSI has to be monotonic in the size of the shift, otherwise the severity
// bands mean nothing. shiftedSample moves `moved` rows out of the bottom decile
// of a 0..999 baseline and into the top one.
func TestScores_MonotonicInShiftSize(t *testing.T) {
	cb := buildNumericBaseline("x", numericValues(1000), 0)

	shiftedSample := func(moved int) []any {
		live := make([]any, 0, 1000)
		for i := moved; i < 1000; i++ {
			live = append(live, float64(i))
		}
		for i := 0; i < moved; i++ {
			live = append(live, float64(950))
		}
		return live
	}

	small, _ := cb.scores(shiftedSample(30))
	large, _ := cb.scores(shiftedSample(300))

	if small <= 0 {
		t.Errorf("psi of a small shift = %v, want > 0", small)
	}
	if small >= large {
		t.Errorf("psi is not monotonic in shift size: small=%v, large=%v", small, large)
	}
	if severityFor(small) != SeverityLow {
		t.Errorf("severity of a 3%% shift = %q (psi %v), want low", severityFor(small), small)
	}
	if severityFor(large) != SeverityHigh {
		t.Errorf("severity of a 30%% shift = %q (psi %v), want high", severityFor(large), large)
	}
	if math.IsInf(large, 0) || math.IsNaN(large) {
		t.Fatal("psi diverged")
	}
}

// An identical live sample must score exactly 0 even when it is only a
// resampling of the same distribution — the bins, not the values, decide.
func TestScores_ResampledIdenticalDistributionIsZero(t *testing.T) {
	cb := buildNumericBaseline("x", numericValues(1000), 0)

	live := make([]any, 0, 1000)
	for i := 0; i < 1000; i++ {
		live = append(live, float64(i))
	}
	if psi, _ := cb.scores(live); psi != 0 {
		t.Errorf("psi = %v, want 0", psi)
	}
}

func TestCategoricalBaseline_UnseenCategoryFallsIntoOther(t *testing.T) {
	cb := buildCategoricalBaseline("city", map[string]int64{
		"jakarta": 60, "bandung": 30, "surabaya": 10,
	}, 0)

	if cb.Kind != KindCategorical {
		t.Fatalf("kind = %q, want %q", cb.Kind, KindCategorical)
	}
	// A category never seen in training must not be dropped: it lands in
	// __other__, and a flood of them is drift.
	live := make([]any, 100)
	for i := range live {
		live[i] = "medan"
	}
	otherIdx := cb.binIndex(BinOther)
	if otherIdx < 0 {
		t.Fatal("categorical baseline has no __other__ bin")
	}
	counts := cb.liveCounts(live)
	if counts[otherIdx] != 100 {
		t.Errorf("__other__ count = %d, want 100", counts[otherIdx])
	}
	psi, _ := cb.scores(live)
	if severityFor(psi) != SeverityHigh {
		t.Errorf("severity = %q (psi %v), want high: every request carries an unseen category",
			severityFor(psi), psi)
	}
}

func TestCategoricalBaseline_CapsCardinality(t *testing.T) {
	counts := map[string]int64{}
	for i := 0; i < maxCategories*3; i++ {
		counts[string(rune('a'+i%26))+string(rune('0'+i/26))] = int64(100 - i)
	}
	cb := buildCategoricalBaseline("id", counts, 0)

	// maxCategories labelled bins + __other__ + __missing__.
	if len(cb.Bins) != maxCategories+2 {
		t.Fatalf("bins = %d, want %d", len(cb.Bins), maxCategories+2)
	}
	if cb.Bins[cb.binIndex(BinOther)].Count == 0 {
		t.Error("__other__ bin should absorb the long tail")
	}
	var sum int64
	for _, b := range cb.Bins {
		sum += b.Count
	}
	if sum != cb.Total {
		t.Errorf("bin counts sum to %d, want total %d", sum, cb.Total)
	}
}

// A caller that stops sending a field, or starts sending nulls, has drifted.
// Absent keys arrive here as nil and must be counted as missing, not skipped.
func TestScores_MissingValuesAreDrift(t *testing.T) {
	cb := buildNumericBaseline("x", numericValues(200), 0)

	live := make([]any, 200)
	for i := range live {
		live[i] = nil
	}
	psi, _ := cb.scores(live)
	if severityFor(psi) != SeverityHigh {
		t.Errorf("severity = %q (psi %v), want high when every value went missing",
			severityFor(psi), psi)
	}
}

func TestAssign_NumericStringsAndBadTypes(t *testing.T) {
	cb := buildNumericBaseline("x", numericValues(100), 0)
	missingIdx := cb.binIndex(BinMissing)

	// jsonb round-trips numbers as float64, but a contract may declare a
	// numeric field a caller sends quoted.
	if got := cb.assign("42"); got == missingIdx {
		t.Error(`assign("42") counted as missing; a numeric string is a number`)
	}
	if got := cb.assign(42.0); got == missingIdx {
		t.Error("assign(42.0) counted as missing")
	}
	// A non-numeric value in a numeric column is not a number; it is absence.
	if got := cb.assign("not-a-number"); got != missingIdx {
		t.Errorf(`assign("not-a-number") = %d, want the missing bin (%d)`, got, missingIdx)
	}
	if got := cb.assign(nil); got != missingIdx {
		t.Errorf("assign(nil) = %d, want the missing bin (%d)", got, missingIdx)
	}
	if got := cb.assign("   "); got != missingIdx {
		t.Errorf("assign(blank) = %d, want the missing bin (%d)", got, missingIdx)
	}
}

// jsonb decodes every number as float64, so a training CSV's "3" and a live
// JSON 3 must resolve to the same categorical label.
func TestToLabel_WholeFloatsMatchCSVIntegers(t *testing.T) {
	cases := map[any]string{
		float64(3):    "3",
		float64(-12):  "-12",
		float64(3.25): "3.25",
		"3":           "3",
		true:          "true",
	}
	for in, want := range cases {
		if got := toLabel(in); got != want {
			t.Errorf("toLabel(%v) = %q, want %q", in, got, want)
		}
	}
}

func TestSeverityFor_Bands(t *testing.T) {
	cases := []struct {
		psi  float64
		want Severity
	}{
		{0, SeverityLow},
		{0.099, SeverityLow},
		{0.1, SeverityMedium},
		{0.199, SeverityMedium},
		{0.2, SeverityHigh},
		{5, SeverityHigh},
	}
	for _, c := range cases {
		if got := severityFor(c.psi); got != c.want {
			t.Errorf("severityFor(%v) = %q, want %q", c.psi, got, c.want)
		}
	}
}

func TestScores_EmptyLiveSampleIsZero(t *testing.T) {
	cb := buildNumericBaseline("x", numericValues(10), 0)
	psi, kl := cb.scores(nil)
	if psi != 0 || kl != 0 {
		t.Errorf("scores(nil) = (%v, %v), want (0, 0)", psi, kl)
	}
}
