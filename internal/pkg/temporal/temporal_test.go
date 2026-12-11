package temporal

import (
	"testing"
	"time"
)

func TestParseAcceptedLayouts(t *testing.T) {
	want := time.Date(2024, 3, 1, 10, 30, 0, 0, time.UTC)
	cases := []struct {
		raw  string
		want time.Time
	}{
		{"2024-03-01T10:30:00Z", want},
		{"2024-03-01T10:30:00", want},
		{"2024-03-01 10:30:00", want},
		{"2024-03-01T10:30:00.000Z", want},
		{"2024-03-01", time.Date(2024, 3, 1, 0, 0, 0, 0, time.UTC)},
	}
	for _, tc := range cases {
		got, err := Parse(tc.raw)
		if err != nil {
			t.Fatalf("Parse(%q) error = %v", tc.raw, err)
		}
		if !got.Equal(tc.want) {
			t.Errorf("Parse(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

// A zoned value must be converted, not truncated: the instant is what matters.
func TestParseNormalizesZoneToUTC(t *testing.T) {
	got, err := Parse("2024-03-01T10:30:00+07:00")
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2024, 3, 1, 3, 30, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Errorf("Parse = %v, want %v", got, want)
	}
	if got.Location() != time.UTC {
		t.Errorf("location = %v, want UTC", got.Location())
	}
}

func TestParseRejectsAmbiguousAndGarbage(t *testing.T) {
	for _, raw := range []string{"01/03/2024", "hello", "", "2024-13-45", "1709289000"} {
		if _, err := Parse(raw); err == nil {
			t.Errorf("Parse(%q) = nil error, want rejection", raw)
		}
	}
}

// Canonical is what makes the runtime see one format regardless of what the
// client sent — every accepted layout must collapse to the same string.
func TestCanonicalCollapsesLayouts(t *testing.T) {
	for _, raw := range []string{
		"2024-03-01T10:30:00Z",
		"2024-03-01T10:30:00",
		"2024-03-01 10:30:00",
		"2024-03-01T10:30:00.000Z",
		"2024-03-01T17:30:00+07:00",
	} {
		got, err := Canonical(raw)
		if err != nil {
			t.Fatalf("Canonical(%q) error = %v", raw, err)
		}
		if got != "2024-03-01T10:30:00Z" {
			t.Errorf("Canonical(%q) = %q, want 2024-03-01T10:30:00Z", raw, got)
		}
	}
}

func TestCanonicalIsIdempotent(t *testing.T) {
	once, err := Canonical("2024-03-01")
	if err != nil {
		t.Fatal(err)
	}
	twice, err := Canonical(once)
	if err != nil {
		t.Fatal(err)
	}
	if once != twice {
		t.Errorf("Canonical not idempotent: %q then %q", once, twice)
	}
}
