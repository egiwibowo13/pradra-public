package feature_engineering

import (
	"encoding/json"
	stderrors "errors"
	"fmt"
	"strconv"
	"time"
)

// TransformFeature is one compiled derived feature: the model-facing feature
// name plus the AST that produces its value.
type TransformFeature struct {
	Name      string `json:"name"`
	Expr      *Node  `json:"expr"`
	Nullable  bool   `json:"nullable"`
	FillValue string `json:"fill_value,omitempty"`
}

// TransformProgram is the serialized, self-contained description of every
// derived feature in a feature set version. It is stored on the version, is
// shipped to the Python runtime with the training job, and is embedded in the
// model artifact so the serving path computes derived features from the exact
// same definition the model was trained on (docs/09: one definition for
// training and serving).
//
// ReferenceTime records the instant that was frozen into the materialized CSV.
// It is metadata only: at serving time the runtime substitutes the request
// time, because a feature like customer_age_days must age with the request,
// not stay pinned to when training data was cut.
type TransformProgram struct {
	ReferenceTime *time.Time         `json:"reference_time,omitempty"`
	Features      []TransformFeature `json:"features"`
}

// IsEmpty reports whether the program has no derived features. Feature sets
// defined before P-088 compile to an empty program and skip the evaluator
// entirely.
func (p *TransformProgram) IsEmpty() bool { return p == nil || len(p.Features) == 0 }

// Map renders the program as a generic map for jsonb storage and for the
// training runtime wire contract.
func (p *TransformProgram) Map() (map[string]any, error) {
	if p == nil {
		return map[string]any{}, nil
	}
	b, err := json.Marshal(p)
	if err != nil {
		return nil, fmt.Errorf("feature_engineering: marshal transform program: %w", err)
	}
	m := map[string]any{}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("feature_engineering: unmarshal transform program: %w", err)
	}
	return m, nil
}

// DecodeProgram reads a program back out of the jsonb map stored on a feature
// set version. An empty or nil map decodes to an empty program, which is how a
// feature set with no derived features round-trips.
func DecodeProgram(m map[string]any) (*TransformProgram, error) {
	prog := &TransformProgram{Features: []TransformFeature{}}
	if len(m) == 0 {
		return prog, nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil, fmt.Errorf("feature_engineering: marshal transform program: %w", err)
	}
	if err := json.Unmarshal(b, prog); err != nil {
		return nil, fmt.Errorf("feature_engineering: decode transform program: %w", err)
	}
	if prog.Features == nil {
		prog.Features = []TransformFeature{}
	}
	return prog, nil
}

// Columns returns every dataset column the program's expressions read, in
// first-seen order.
func (p *TransformProgram) Columns() []string {
	if p == nil {
		return nil
	}
	seen := map[string]bool{}
	out := []string{}
	for _, tf := range p.Features {
		for _, col := range tf.Expr.Columns() {
			if !seen[col] {
				seen[col] = true
				out = append(out, col)
			}
		}
	}
	return out
}

// ColumnRequirements maps each source column to whether a caller must always
// supply it. A column may be omitted only when *every* derived feature reading
// it is nullable: if any non-nullable feature depends on it, a missing value
// silently becomes that feature's fill value (P-089).
func (p *TransformProgram) ColumnRequirements() map[string]bool {
	if p == nil {
		return nil
	}
	req := map[string]bool{}
	for _, tf := range p.Features {
		for _, col := range tf.Expr.Columns() {
			req[col] = req[col] || !tf.Nullable
		}
	}
	return req
}

// CompileProgram parses every transform expression in the feature set and
// returns the executable program. refTime is the instant `reference_time`
// resolves to for this compilation.
func CompileProgram(fs *FeatureSet, refTime time.Time) (*TransformProgram, error) {
	prog := &TransformProgram{Features: []TransformFeature{}}
	if !refTime.IsZero() {
		t := refTime.UTC()
		prog.ReferenceTime = &t
	}
	for _, f := range fs.Features {
		if f.Transform == "" {
			continue
		}
		expr, err := ParseExpression(f.Transform)
		if err != nil {
			return nil, fmt.Errorf("feature %q: %w", f.OutputName(), err)
		}
		prog.Features = append(prog.Features, TransformFeature{
			Name:      f.OutputName(),
			Expr:      expr,
			Nullable:  f.Nullable,
			FillValue: f.FillValue,
		})
	}
	return prog, nil
}

// evalTransform evaluates one derived feature against a row, applying the
// feature's null policy: a missing or empty source column yields the fill
// value (or an empty cell when the feature is nullable) rather than failing
// the whole materialization. Any other error — a non-numeric column, an
// unparseable datetime, division by zero — is returned to the caller.
func evalTransform(tf TransformFeature, row map[string]string, refTime time.Time) (string, error) {
	v, err := EvalNode(tf.Expr, row, refTime)
	if err != nil {
		var nullErr *ErrNullValue
		if stderrors.As(err, &nullErr) {
			if tf.Nullable {
				return "", nil
			}
			return tf.FillValue, nil
		}
		return "", fmt.Errorf("transform %q: %w", tf.Name, err)
	}
	return formatFloat(v), nil
}

// formatFloat renders a derived value with the shortest representation that
// round-trips, so the CSV cell and the serving-time value agree.
func formatFloat(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
