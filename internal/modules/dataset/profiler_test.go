package dataset

import (
	"strings"
	"testing"
)

func TestProfilerValidCSV(t *testing.T) {
	p := NewProfiler(0)
	csv := "name,age,city\nAlice,30,Jakarta\nBob,25,Bandung\nCarol,,Surabaya\n"
	schema, stats, report, err := p.Profile(strings.NewReader(csv))
	if err != nil {
		t.Fatalf("Profile: %v", err)
	}
	if !report.Passed {
		t.Errorf("expected passed, got issues %+v", report.Issues)
	}
	if len(schema) != 3 {
		t.Fatalf("schema cols = %d, want 3", len(schema))
	}
	if schema[0].Name != "name" || schema[0].Type != "string" {
		t.Errorf("col0 = %+v", schema[0])
	}
	if schema[1].Type != "number" {
		t.Errorf("age type = %q, want number", schema[1].Type)
	}
	if stats.RowCount != 3 {
		t.Errorf("row count = %d, want 3", stats.RowCount)
	}
	if stats.ColumnCount != 3 {
		t.Errorf("column count = %d, want 3", stats.ColumnCount)
	}
	// age column missing one value (Carol)
	age := findStat(stats.Columns, "age")
	if age == nil {
		t.Fatal("age stat not found")
	}
	if age.MissingCount != 1 {
		t.Errorf("age missing = %d, want 1", age.MissingCount)
	}
	if age.Mean == nil || *age.Mean < 27 || *age.Mean > 28 {
		t.Errorf("age mean = %v, want ~27.5", age.Mean)
	}
	if age.Min == nil || *age.Min != 25 {
		t.Errorf("age min = %v, want 25", age.Min)
	}
	if age.Max == nil || *age.Max != 30 {
		t.Errorf("age max = %v, want 30", age.Max)
	}
	if age.DistinctCount != 2 {
		t.Errorf("age distinct = %d, want 2", age.DistinctCount)
	}
	// city column is categorical with top values
	city := findStat(stats.Columns, "city")
	if city == nil || city.Type != "string" {
		t.Fatalf("city stat bad: %+v", city)
	}
	if city.DistinctCount != 3 {
		t.Errorf("city distinct = %d, want 3", city.DistinctCount)
	}
}

func TestProfilerDuplicateColumns(t *testing.T) {
	p := NewProfiler(0)
	csv := "a,a\n1,2\n"
	_, _, report, err := p.Profile(strings.NewReader(csv))
	if err != nil {
		t.Fatalf("Profile: %v", err)
	}
	if report.Passed {
		t.Errorf("expected failure for duplicate columns, got passed")
	}
	if !hasIssue(report, "duplicate_columns") {
		t.Errorf("expected duplicate_columns issue, got %+v", report.Issues)
	}
}

func TestProfilerEmptyDataset(t *testing.T) {
	p := NewProfiler(0)
	// header only, no data rows
	csv := "a,b\n"
	_, _, report, err := p.Profile(strings.NewReader(csv))
	if err != nil {
		t.Fatalf("Profile: %v", err)
	}
	if report.Passed {
		t.Errorf("expected failure for empty dataset")
	}
	if !hasIssue(report, "row_count") {
		t.Errorf("expected row_count issue, got %+v", report.Issues)
	}
}

func TestProfilerDuplicateRows(t *testing.T) {
	p := NewProfiler(0)
	csv := "a,b\n1,2\n1,2\n3,4\n"
	_, stats, _, err := p.Profile(strings.NewReader(csv))
	if err != nil {
		t.Fatalf("Profile: %v", err)
	}
	if stats.DuplicateRowCount != 1 {
		t.Errorf("duplicate rows = %d, want 1", stats.DuplicateRowCount)
	}
	if stats.DuplicateRatio <= 0 {
		t.Errorf("duplicate ratio = %v, want > 0", stats.DuplicateRatio)
	}
}

func TestProfilerMaxRowsCap(t *testing.T) {
	p := NewProfiler(2)
	csv := "a\n1\n2\n3\n4\n"
	_, stats, _, err := p.Profile(strings.NewReader(csv))
	if err != nil {
		t.Fatalf("Profile: %v", err)
	}
	if stats.RowCount != 2 {
		t.Errorf("row count = %d, want 2 (capped)", stats.RowCount)
	}
}

func TestProfilerUnreadable(t *testing.T) {
	p := NewProfiler(0)
	// No header at all -> csv reader returns EOF on first read
	_, _, _, err := p.Profile(strings.NewReader(""))
	if err == nil {
		t.Fatal("expected error for empty input")
	}
}

func findStat(cols []Stats, name string) *Stats {
	for i := range cols {
		if cols[i].Name == name {
			return &cols[i]
		}
	}
	return nil
}

func hasIssue(r ValidationReport, check string) bool {
	for _, i := range r.Issues {
		if i.Check == check {
			return true
		}
	}
	return false
}
