package monitoring

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// maxBaselineRows bounds how many rows of the training CSV are read when
// building a baseline. A distribution is a summary: past a few hundred
// thousand rows the extra rows move the bin edges by nothing, and reading the
// whole of a large dataset into memory would be the only cost.
const maxBaselineRows = 200_000

// buildBaseline reads the training CSV and bins the requested input columns
// plus the target column.
//
// The columns are read from the *raw dataset version* CSV, not from the
// materialized feature set CSV. The materialized CSV holds label-encoded and
// scaled values whose encoding is chosen per materialization, whereas live
// prediction inputs arrive as raw contract values. Comparing the two would
// compare integers against strings and report drift that is pure encoding.
//
// columns that are absent from the CSV header are skipped rather than erroring:
// a capability may declare an input the training dataset never carried (a
// pass-through field), and that is not a reason to leave the deployment
// unmonitored.
func buildBaseline(r io.Reader, columns []string, targetColumn string) (features []ColumnBaseline, target *ColumnBaseline, rowCount int64, err error) {
	rd := csv.NewReader(r)
	rd.FieldsPerRecord = -1
	header, err := rd.Read()
	if err != nil {
		return nil, nil, 0, fmt.Errorf("monitoring: read baseline CSV header: %w", err)
	}
	for i := range header {
		header[i] = strings.TrimSpace(header[i])
	}

	// Column name → position, restricted to what we actually need.
	want := map[string]int{}
	for _, c := range columns {
		if pos := indexOf(header, c); pos >= 0 {
			want[c] = pos
		}
	}
	targetPos := -1
	if targetColumn != "" {
		targetPos = indexOf(header, targetColumn)
	}
	if len(want) == 0 && targetPos < 0 {
		return nil, nil, 0, fmt.Errorf("monitoring: training data has none of the capability's input columns")
	}

	values := make(map[string][]string, len(want))
	var targetValues []string
	for {
		rec, err := rd.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, rowCount, fmt.Errorf("monitoring: read baseline CSV row: %w", err)
		}
		if rowCount >= maxBaselineRows {
			break
		}
		rowCount++
		for name, pos := range want {
			values[name] = append(values[name], cell(rec, pos))
		}
		if targetPos >= 0 {
			targetValues = append(targetValues, cell(rec, targetPos))
		}
	}

	// Emit in the caller's column order so the stored baseline is stable.
	for _, c := range columns {
		if _, ok := want[c]; !ok {
			continue
		}
		features = append(features, binColumn(c, values[c]))
	}
	if targetPos >= 0 {
		t := binColumn(targetColumn, targetValues)
		target = &t
	}
	return features, target, rowCount, nil
}

// binColumn infers whether a column is numeric or categorical the same way the
// dataset profiler does (P-031: numeric only when every non-empty value parses
// as a float) and bins it accordingly.
func binColumn(name string, raw []string) ColumnBaseline {
	var missing int64
	var numeric []float64
	counts := map[string]int64{}
	allNumeric := true
	for _, v := range raw {
		v = strings.TrimSpace(v)
		if v == "" {
			missing++
			continue
		}
		counts[v]++
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			allNumeric = false
			continue
		}
		numeric = append(numeric, f)
	}
	if allNumeric && len(numeric) > 0 {
		return buildNumericBaseline(name, numeric, missing)
	}
	return buildCategoricalBaseline(name, counts, missing)
}

func indexOf(header []string, name string) int {
	for i, h := range header {
		if h == name {
			return i
		}
	}
	return -1
}

func cell(rec []string, pos int) string {
	if pos < 0 || pos >= len(rec) {
		return ""
	}
	return rec[pos]
}
