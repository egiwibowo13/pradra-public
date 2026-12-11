package feature_engineering

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"
	"time"
)

func mustParse(t *testing.T, src string) *Node {
	t.Helper()
	n, err := ParseExpression(src)
	if err != nil {
		t.Fatalf("ParseExpression(%q) error = %v", src, err)
	}
	return n
}

func TestParseExpressionValid(t *testing.T) {
	cases := []struct {
		src     string
		columns []string
	}{
		{"temp_in - temp_out", []string{"temp_in", "temp_out"}},
		{"a + b * c", []string{"a", "b", "c"}},
		{"(a + b) * 2", []string{"a", "b"}},
		{"-a", []string{"a"}},
		{"a / 2.5", []string{"a"}},
		{"days_since(reference_time, signup_date)", []string{"signup_date"}},
		{"months_since(reference_time, install_date)", []string{"install_date"}},
		{"years_since(end_date, start_date)", []string{"end_date", "start_date"}},
		{"days_since(reference_time, signup_date) / 7", []string{"signup_date"}},
		{"  spaced   +   out  ", []string{"spaced", "out"}},
	}
	for _, tc := range cases {
		n := mustParse(t, tc.src)
		got := n.Columns()
		if len(got) != len(tc.columns) {
			t.Fatalf("%q: columns = %v, want %v", tc.src, got, tc.columns)
		}
		for i := range got {
			if got[i] != tc.columns[i] {
				t.Fatalf("%q: columns = %v, want %v", tc.src, got, tc.columns)
			}
		}
	}
}

// The parser is the security boundary: anything outside the whitelist must be
// rejected at save time, never stored and never handed to an evaluator.
func TestParseExpressionRejectsNonWhitelisted(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{"empty", ""},
		{"blank", "   "},
		{"unknown function", "exec('rm -rf /')"},
		{"python-ish call", "__import__(os)"},
		{"unknown func with valid args", "sqrt(a, b)"},
		{"nested call", "days_since(reference_time, days_since(a, b))"},
		{"call arity 1", "days_since(reference_time)"},
		{"call arity 3", "days_since(reference_time, a, b)"},
		{"arithmetic inside date-diff", "days_since(reference_time, a + b)"},
		{"modulo operator", "a % b"},
		{"power operator", "a ^ b"},
		{"comparison", "a > b"},
		{"boolean and", "a && b"},
		{"assignment", "a = b"},
		{"string literal", "'abc'"},
		{"attribute access", "a.b"},
		{"index", "a[0]"},
		{"semicolon chain", "a; b"},
		{"unbalanced paren", "(a + b"},
		{"trailing operator", "a +"},
		{"trailing input", "a b"},
		{"bare number call", "2(a)"},
		{"unknown char", "a $ b"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseExpression(tc.src); err == nil {
				t.Fatalf("ParseExpression(%q) = nil error, want rejection", tc.src)
			}
		})
	}
}

func TestParseExpressionPrecedenceAndAssociativity(t *testing.T) {
	row := map[string]string{"a": "2", "b": "3", "c": "4"}
	ref := time.Time{}
	cases := []struct {
		src  string
		want float64
	}{
		{"a + b * c", 14},
		{"(a + b) * c", 20},
		{"a - b - c", -5},  // left-associative
		{"c / a / a", 1},   // left-associative
		{"-a + b", 1},      // unary minus binds tighter than +
		{"a * -b", -6},     // unary minus in a factor position
		{"2 * (a + 1)", 6}, // literal folding is not required, just correctness
	}
	for _, tc := range cases {
		got, err := EvalNode(mustParse(t, tc.src), row, ref)
		if err != nil {
			t.Fatalf("%q: eval error = %v", tc.src, err)
		}
		if got != tc.want {
			t.Errorf("%q = %v, want %v", tc.src, got, tc.want)
		}
	}
}

func TestEvalArithmeticErrors(t *testing.T) {
	row := map[string]string{"a": "1", "zero": "0", "text": "abc"}
	ref := time.Time{}

	if _, err := EvalNode(mustParse(t, "a / zero"), row, ref); err == nil ||
		!strings.Contains(err.Error(), "division by zero") {
		t.Errorf("a / zero error = %v, want division by zero", err)
	}
	if _, err := EvalNode(mustParse(t, "a + text"), row, ref); err == nil ||
		!strings.Contains(err.Error(), "not numeric") {
		t.Errorf("a + text error = %v, want non-numeric column", err)
	}
	// reference_time is an instant, not a number: using it in arithmetic must
	// fail rather than coerce to a unix timestamp.
	if _, err := EvalNode(mustParse(t, "reference_time - a"), row, time.Now()); err == nil {
		t.Error("reference_time - a = nil error, want rejection")
	}
	var nullErr *ErrNullValue
	_, err := EvalNode(mustParse(t, "a + missing"), row, ref)
	if err == nil || !errors.As(err, &nullErr) {
		t.Errorf("a + missing error = %v, want ErrNullValue", err)
	}
}

func TestEvalDateDiff(t *testing.T) {
	ref := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	row := map[string]string{
		"signup_date": "2024-01-01",
		"rfc3339":     "2024-01-01T00:00:00Z",
		"spaced":      "2024-01-01 00:00:00",
		"naive":       "2024-01-01T00:00:00",
	}
	// 2024 is a leap year: 366 days.
	for _, col := range []string{"signup_date", "rfc3339", "spaced", "naive"} {
		got, err := EvalNode(mustParse(t, "days_since(reference_time, "+col+")"), row, ref)
		if err != nil {
			t.Fatalf("%s: %v", col, err)
		}
		if got != 366 {
			t.Errorf("days_since(reference_time, %s) = %v, want 366", col, got)
		}
	}

	months, err := EvalNode(mustParse(t, "months_since(reference_time, signup_date)"), row, ref)
	if err != nil {
		t.Fatal(err)
	}
	if want := 366 / 30.436875; math.Abs(months-want) > 1e-9 {
		t.Errorf("months_since = %v, want %v", months, want)
	}
	years, err := EvalNode(mustParse(t, "years_since(reference_time, signup_date)"), row, ref)
	if err != nil {
		t.Fatal(err)
	}
	if want := 366 / 365.2425; math.Abs(years-want) > 1e-9 {
		t.Errorf("years_since = %v, want %v", years, want)
	}

	// Argument order matters: b after a yields a negative age.
	neg, err := EvalNode(mustParse(t, "days_since(signup_date, reference_time)"), row, ref)
	if err != nil {
		t.Fatal(err)
	}
	if neg != -366 {
		t.Errorf("reversed days_since = %v, want -366", neg)
	}
}

func TestEvalDateDiffRejectsBadDatetime(t *testing.T) {
	row := map[string]string{"not_a_date": "hello"}
	_, err := EvalNode(mustParse(t, "days_since(reference_time, not_a_date)"), row, time.Now())
	if err == nil || !strings.Contains(err.Error(), "not a recognized datetime") {
		t.Errorf("error = %v, want datetime parse failure", err)
	}
}

// The AST crosses a process boundary as JSON on its way to the Python runtime,
// so it must round-trip without losing the program.
func TestNodeJSONRoundTrip(t *testing.T) {
	src := "days_since(reference_time, signup_date) / 7 + (a - b) * 2"
	n := mustParse(t, src)
	b, err := json.Marshal(n)
	if err != nil {
		t.Fatal(err)
	}
	var back Node
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	row := map[string]string{"signup_date": "2024-12-25", "a": "10", "b": "4"}
	ref := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	want, err := EvalNode(n, row, ref)
	if err != nil {
		t.Fatal(err)
	}
	got, err := EvalNode(&back, row, ref)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("round-tripped eval = %v, want %v", got, want)
	}
}

// A deserialized program must not be able to smuggle in a node kind or
// function the parser would never produce.
func TestEvalRejectsForgedProgram(t *testing.T) {
	row := map[string]string{"a": "1"}
	forgedKind := &Node{Kind: NodeKind("exec"), Name: "rm -rf /"}
	if _, err := EvalNode(forgedKind, row, time.Now()); err == nil {
		t.Error("forged node kind evaluated, want rejection")
	}
	forgedFn := &Node{Kind: KindCall, Fn: "system", Args: []*Node{{Kind: KindColumn, Name: "a"}, {Kind: KindRefTime}}}
	if _, err := EvalNode(forgedFn, row, time.Now()); err == nil {
		t.Error("forged function evaluated, want rejection")
	}
	forgedOp := &Node{Kind: KindBinary, Op: "**", Left: &Node{Kind: KindNumber, Value: 2}, Right: &Node{Kind: KindNumber, Value: 3}}
	if _, err := EvalNode(forgedOp, row, time.Now()); err == nil {
		t.Error("forged operator evaluated, want rejection")
	}
}

func TestParseTimeValue(t *testing.T) {
	for _, raw := range []string{
		"2024-03-01",
		"2024-03-01T10:30:00Z",
		"2024-03-01T10:30:00.500Z",
		"2024-03-01 10:30:00",
		"2024-03-01T10:30:00",
	} {
		if _, err := ParseTimeValue(raw); err != nil {
			t.Errorf("ParseTimeValue(%q) error = %v", raw, err)
		}
	}
	if _, err := ParseTimeValue("01/03/2024"); err == nil {
		t.Error("ParseTimeValue accepted an ambiguous format")
	}
}
