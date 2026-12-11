package dataset

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Profiler infers a CSV schema and computes per-column statistics by streaming
// the staged source file. It is the P-031 validation & statistics engine.
//
// The implementation is intentionally bounded: it reads the whole file via the
// encoding/csv reader (loaded into memory by the caller via storage.Get). For
// very large datasets a streaming/Python runtime will replace this in a later
// plan; the storage layout and DB shape stay stable.
type Profiler struct {
	maxRows int // safety cap; 0 means unlimited
}

// NewProfiler builds a Profiler. maxRows caps how many data rows are profiled;
// 0 disables the cap.
func NewProfiler(maxRows int) *Profiler {
	return &Profiler{maxRows: maxRows}
}

// Stats are the computed statistics for a single column.
type Stats struct {
	Name          string       `json:"name"`
	Type          string       `json:"type"`
	Count         int64        `json:"count"`
	MissingCount  int64        `json:"missing_count"`
	MissingRatio  float64      `json:"missing_ratio"`
	DistinctCount int64        `json:"distinct_count"`
	Min           *float64     `json:"min,omitempty"`
	Max           *float64     `json:"max,omitempty"`
	Mean          *float64     `json:"mean,omitempty"`
	Std           *float64     `json:"std,omitempty"`
	TopValues     []ValueCount `json:"top_values,omitempty"`
	SampleValues  []string     `json:"sample_values,omitempty"`
}

// ValueCount is a categorical frequency entry.
type ValueCount struct {
	Value string `json:"value"`
	Count int64  `json:"count"`
}

// DatasetStats is the full profiling result stored on the dataset record.
type DatasetStats struct {
	RowCount          int64   `json:"row_count"`
	ColumnCount       int     `json:"column_count"`
	DuplicateRowCount int64   `json:"duplicate_row_count"`
	DuplicateRatio    float64 `json:"duplicate_ratio"`
	Columns           []Stats `json:"columns"`
}

// ValidationIssue is a single quality problem found during validation.
type ValidationIssue struct {
	Check   string `json:"check"`
	Column  string `json:"column,omitempty"`
	Row     int    `json:"row,omitempty"`
	Message string `json:"message"`
}

// ValidationReport is the validation result stored on the dataset record.
type ValidationReport struct {
	Passed bool              `json:"passed"`
	Issues []ValidationIssue `json:"issues"`
}

// Profile reads the CSV from r, infers column types, computes statistics, and
// runs quality checks. It returns the schema snapshot, statistics, and the
// validation report. A dataset is considered valid when it has at least one
// data row and at least one column with no duplicate column names.
func (p *Profiler) Profile(r io.Reader) ([]Column, DatasetStats, ValidationReport, error) {
	rd := csv.NewReader(r)
	rd.FieldsPerRecord = -1 // tolerate ragged rows; we validate ourselves
	header, err := rd.Read()
	if err != nil {
		return nil, DatasetStats{}, ValidationReport{}, domerr.New(domerr.CodeInvalidInput,
			"cannot read CSV header: "+err.Error())
	}
	colCount := len(header)
	if colCount == 0 {
		return nil, DatasetStats{}, ValidationReport{Passed: false, Issues: []ValidationIssue{
			{Check: "schema", Message: "dataset has no columns"},
		}}, nil
	}

	// Detect duplicate column names.
	seen := map[string]int{}
	var issues []ValidationIssue
	for i, h := range header {
		h = strings.TrimSpace(h)
		if h == "" {
			issues = append(issues, ValidationIssue{Check: "schema", Column: h,
				Message: fmt.Sprintf("column %d has an empty name", i)})
		}
		seen[h]++
		if seen[h] > 1 {
			issues = append(issues, ValidationIssue{Check: "duplicate_columns", Column: h,
				Message: fmt.Sprintf("column name %q appears more than once", h)})
		}
	}

	schema := make([]Column, colCount)
	for i, h := range header {
		schema[i] = Column{Name: strings.TrimSpace(h), Type: "string"}
	}

	// Per-column accumulators.
	colData := make([][]string, colCount)
	seenRows := map[string]int64{}
	var rowCount, duplicateRowCount int64
	for {
		rec, err := rd.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			issues = append(issues, ValidationIssue{Check: "parse", Row: int(rowCount + 1),
				Message: "row parse error: " + err.Error()})
			continue
		}
		if p.maxRows > 0 && rowCount >= int64(p.maxRows) {
			break
		}
		rowCount++
		// pad/truncate to header length for stable column indexing
		if len(rec) < colCount {
			rec = append(rec, make([]string, colCount-len(rec))...)
		} else if len(rec) > colCount {
			rec = rec[:colCount]
		}
		for i := 0; i < colCount; i++ {
			colData[i] = append(colData[i], rec[i])
		}
		key := strings.Join(rec, "\x00")
		seenRows[key]++
		if seenRows[key] == 2 {
			duplicateRowCount++
		}
	}

	// Infer types and compute stats per column.
	stats := make([]Stats, colCount)
	for i := 0; i < colCount; i++ {
		stats[i] = computeColumnStats(schema[i].Name, colData[i])
		// promote column type from the inferred per-column type
		schema[i].Type = stats[i].Type
	}

	datasetStats := DatasetStats{
		RowCount:          rowCount,
		ColumnCount:       colCount,
		DuplicateRowCount: duplicateRowCount,
		DuplicateRatio:    0,
		Columns:           stats,
	}
	if rowCount > 0 {
		datasetStats.DuplicateRatio = roundFloat(float64(duplicateRowCount)/float64(rowCount), 6)
	}

	// Row-count / empty checks.
	if rowCount == 0 {
		issues = append(issues, ValidationIssue{Check: "row_count", Message: "dataset has no data rows"})
	}

	report := ValidationReport{Passed: len(issues) == 0, Issues: issues}
	return schema, datasetStats, report, nil
}

func computeColumnStats(name string, vals []string) Stats {
	s := Stats{Name: name, Count: int64(len(vals))}
	var missing int64
	distinct := map[string]int64{}
	var numeric []float64
	allNumeric := true
	hasValue := false
	for _, v := range vals {
		if strings.TrimSpace(v) == "" {
			missing++
			continue
		}
		hasValue = true
		distinct[v]++
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			numeric = append(numeric, f)
		} else {
			allNumeric = false
		}
	}
	s.MissingCount = missing
	if s.Count > 0 {
		s.MissingRatio = roundFloat(float64(missing)/float64(s.Count), 6)
	}
	s.DistinctCount = int64(len(distinct))

	if hasValue && allNumeric && len(numeric) > 0 {
		s.Type = "number"
		sum := 0.0
		min := math.Inf(1)
		max := math.Inf(-1)
		for _, f := range numeric {
			sum += f
			if f < min {
				min = f
			}
			if f > max {
				max = f
			}
		}
		mean := sum / float64(len(numeric))
		var sq float64
		for _, f := range numeric {
			sq += (f - mean) * (f - mean)
		}
		std := math.Sqrt(sq / float64(len(numeric)))
		s.Min = &min
		s.Max = &max
		m := roundFloat(mean, 6)
		sd := roundFloat(std, 6)
		s.Mean = &m
		s.Std = &sd
	} else {
		s.Type = "string"
		s.TopValues = topValues(distinct, 10)
		s.SampleValues = sampleValues(distinct, 5)
	}
	return s
}

func topValues(counts map[string]int64, n int) []ValueCount {
	out := make([]ValueCount, 0, len(counts))
	for v, c := range counts {
		out = append(out, ValueCount{Value: v, Count: c})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count == out[j].Count {
			return out[i].Value < out[j].Value
		}
		return out[i].Count > out[j].Count
	})
	if len(out) > n {
		out = out[:n]
	}
	return out
}

func sampleValues(counts map[string]int64, n int) []string {
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if len(keys) > n {
		keys = keys[:n]
	}
	return keys
}

func roundFloat(f float64, precision int) float64 {
	pow := math.Pow(10, float64(precision))
	return math.Round(f*pow) / pow
}

// statsToMap converts DatasetStats into a map[string]any so it can be stored in
// the jsonb statistics column and round-tripped through the Dataset struct.
func statsToMap(s DatasetStats) (map[string]any, error) {
	b, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	m := map[string]any{}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return m, nil
}

// reportToMap converts ValidationReport into a map[string]any for jsonb storage.
func reportToMap(r ValidationReport) (map[string]any, error) {
	b, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	m := map[string]any{}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return m, nil
}
