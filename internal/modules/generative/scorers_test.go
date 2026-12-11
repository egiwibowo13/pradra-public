package generative

import (
	"encoding/json"
	"math"
	"testing"
)

func TestJaccardSimilarity(t *testing.T) {
	cases := []struct {
		a, b string
		want float64
	}{
		{"hello world", "hello world", 1},
		{"", "", 1},
		{"hello", "", 0},
		{"the cat sat", "the dog sat", 0.5}, // {the,cat,sat} vs {the,dog,sat}: 2/4
		{"A B", "b a", 1},                   // case-insensitive
	}
	for _, c := range cases {
		got := jaccardSimilarity(c.a, c.b)
		if math.Abs(got-c.want) > 1e-9 {
			t.Errorf("jaccard(%q,%q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestExtractionMatch(t *testing.T) {
	ref := map[string]any{"total": 99.0, "vendor": "Acme"}

	// Exact match (numeric and normalized string).
	rate, exact := extractionMatch(map[string]any{"total": 99.0, "vendor": "acme"}, ref)
	if rate != 1 || !exact {
		t.Errorf("full match: rate=%v exact=%v", rate, exact)
	}

	// One field wrong → half, not exact.
	rate, exact = extractionMatch(map[string]any{"total": 1.0, "vendor": "Acme"}, ref)
	if rate != 0.5 || exact {
		t.Errorf("partial: rate=%v exact=%v", rate, exact)
	}

	// Missing field (nil) does not match a non-nil reference.
	rate, exact = extractionMatch(map[string]any{"vendor": "Acme"}, ref)
	if rate != 0.5 || exact {
		t.Errorf("missing: rate=%v exact=%v", rate, exact)
	}

	// Empty reference: nothing to disagree about.
	if r, e := extractionMatch(map[string]any{}, map[string]any{}); r != 1 || !e {
		t.Errorf("empty ref: rate=%v exact=%v", r, e)
	}
}

func TestValuesEqualNumericAcrossTypes(t *testing.T) {
	if !valuesEqual(json.Number("99"), 99.0) {
		t.Error("json.Number 99 should equal float 99")
	}
	// Fuzzy: a string "99" matches numeric 99 via normalized string form — lenient
	// on purpose, since a golden reference and a model output can differ in type.
	if !valuesEqual("99", 99.0) {
		t.Error("string '99' should fuzzy-equal 99")
	}
	if valuesEqual("acme", 99.0) {
		t.Error("non-numeric string should not equal a number")
	}
	if !valuesEqual(nil, nil) {
		t.Error("nil should equal nil")
	}
	if valuesEqual(nil, "x") {
		t.Error("nil should not equal a value")
	}
}

func TestReferenceText(t *testing.T) {
	if got := referenceText(map[string]any{"prediction": "hi"}, "prediction"); got != "hi" {
		t.Errorf("primary field: %q", got)
	}
	if got := referenceText(map[string]any{"reference": "hi"}, "summary"); got != "hi" {
		t.Errorf("reference fallback: %q", got)
	}
	if got := referenceText(map[string]any{"only": "hi"}, "summary"); got != "hi" {
		t.Errorf("single-value fallback: %q", got)
	}
}

func TestParseJudgeScore(t *testing.T) {
	cases := []struct {
		raw    string
		want   float64
		wantOK bool
	}{
		{"0.9", 0.9, true},
		{"Score: 8/10", 0.8, true}, // first number 8 on 0..10 scale
		{"95", 0.95, true},         // 0..100 scale
		{"1", 1, true},
		{"no number here", 0, false},
		{"-2", 0, true}, // clamped
	}
	for _, c := range cases {
		got, ok := parseJudgeScore(c.raw)
		if ok != c.wantOK || (ok && math.Abs(got-c.want) > 1e-9) {
			t.Errorf("parseJudgeScore(%q) = %v,%v want %v,%v", c.raw, got, ok, c.want, c.wantOK)
		}
	}
}

func TestJudgePromptSeparatesData(t *testing.T) {
	system, user := judgePrompt("Be strict.", "the input", "the candidate", "the reference")
	if !contains(system, "Be strict.") || !contains(system, "0 to 1") {
		t.Errorf("system missing rubric or scale: %q", system)
	}
	// Candidate/reference live in the DATA slot, delimited — not in the instruction.
	if !contains(user, "CANDIDATE ANSWER") || !contains(user, "the candidate") {
		t.Errorf("user prompt missing candidate: %q", user)
	}
	if contains(system, "the candidate") {
		t.Error("candidate output leaked into the trusted system prompt")
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
