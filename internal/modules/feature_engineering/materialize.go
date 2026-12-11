package feature_engineering

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// materializeCSV reads the dataset version source, applies the feature set
// transforms to every row, and writes a model-ready CSV to w with a header row
// (feature names then target) followed by the transformed values. It returns
// the number of data rows written. This is the full-dataset counterpart of
// transformPreview used to freeze feature set versions (P-034).
//
// Derived features (P-088) are evaluated before encoding, against refTime — the
// creation time of the source dataset version — so the frozen CSV is
// reproducible.
func materializeCSV(fs *FeatureSet, r io.Reader, w io.Writer, refTime time.Time) (int64, error) {
	rd := csv.NewReader(r)
	rd.FieldsPerRecord = -1
	header, err := rd.Read()
	if err != nil {
		return 0, domerr.New(domerr.CodeInvalidInput, "cannot read CSV header: "+err.Error())
	}
	p, err := project(fs, header, refTime)
	if err != nil {
		return 0, err
	}

	wr := csv.NewWriter(w)
	outHeader := p.columns(fs.TargetColumn)
	if err := wr.Write(outHeader); err != nil {
		return 0, fmt.Errorf("feature_engineering: write header: %w", err)
	}

	labelEncoders := map[string]map[string]int{}
	var rowCount int64
	for {
		rec, err := rd.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return rowCount, fmt.Errorf("feature_engineering: read row: %w", err)
		}
		derived, err := p.derived(rec, refTime)
		if err != nil {
			return rowCount, err
		}
		row := make([]string, 0, len(outHeader))
		for i, f := range fs.Features {
			name := p.featureNames[i]
			if f.IsDerived() {
				row = append(row, derived[name])
				continue
			}
			raw := ""
			if pos := p.featureIdx[i]; pos < len(rec) {
				raw = rec[pos]
			}
			row = append(row, encodeValue(f, raw, labelEncoders))
		}
		if p.targetPos >= 0 && p.targetPos < len(rec) {
			row = append(row, rec[p.targetPos])
		}
		if err := wr.Write(row); err != nil {
			return rowCount, fmt.Errorf("feature_engineering: write row: %w", err)
		}
		rowCount++
	}
	wr.Flush()
	if err := wr.Error(); err != nil {
		return rowCount, fmt.Errorf("feature_engineering: flush: %w", err)
	}
	return rowCount, nil
}

// encodeValue produces the string representation of a transformed value for
// the materialized CSV output. It mirrors transformValue but always returns a
// string (CSV cells are text).
func encodeValue(f Feature, raw string, labelEncoders map[string]map[string]int) string {
	if raw == "" {
		if f.Nullable {
			return ""
		}
		return f.FillValue
	}
	switch f.Role {
	case "numerical":
		if _, err := strconv.ParseFloat(raw, 64); err == nil {
			return raw
		}
		return ""
	case "boolean":
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "true", "1", "yes", "y":
			return "true"
		case "false", "0", "no", "n":
			return "false"
		}
		return ""
	case "categorical":
		enc := labelEncoders[f.Column]
		if enc == nil {
			enc = map[string]int{}
			labelEncoders[f.Column] = enc
		}
		if _, ok := enc[raw]; !ok {
			enc[raw] = len(enc)
		}
		return strconv.Itoa(enc[raw])
	default:
		return raw
	}
}
