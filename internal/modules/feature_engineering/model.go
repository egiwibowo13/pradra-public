// Package feature_engineering implements the feature set module (P-033,
// P-034): defining feature mappings, target, encoding, and scaling derived
// from a dataset version, with a preview of the transformed sample rows.
//
// See docs/09-feature-engineering.md and plans/P-033-feature-set-definition.md.
package feature_engineering

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Status is the lifecycle state of a feature set definition.
type Status string

const (
	StatusDraft      Status = "draft"
	StatusActive     Status = "active"
	StatusDeprecated Status = "deprecated"
)

// Valid reports whether s is a known status.
func (s Status) Valid() bool {
	switch s {
	case StatusDraft, StatusActive, StatusDeprecated:
		return true
	}
	return false
}

// ProblemType is the supervised learning task type (docs/09). Empty means
// unsupervised (no target).
type ProblemType string

const (
	ProblemClassification ProblemType = "classification"
	ProblemRegression     ProblemType = "regression"
)

// Valid reports whether p is a known problem type (or empty for unsupervised).
func (p ProblemType) Valid() bool {
	switch p {
	case "", ProblemClassification, ProblemRegression:
		return true
	}
	return false
}

// Encoding is the categorical encoding strategy (docs/09).
type Encoding string

const (
	EncodingNone      Encoding = "none"
	EncodingOneHot    Encoding = "one_hot"
	EncodingLabel     Encoding = "label"
	EncodingFrequency Encoding = "frequency"
)

// Valid reports whether e is a known encoding (empty is treated as none).
func (e Encoding) Valid() bool {
	switch e {
	case "", EncodingNone, EncodingOneHot, EncodingLabel, EncodingFrequency:
		return true
	}
	return false
}

// Scaling is the numeric scaling strategy (docs/09).
type Scaling string

const (
	ScalingNone     Scaling = "none"
	ScalingStandard Scaling = "standard"
	ScalingMinMax   Scaling = "min_max"
	ScalingRobust   Scaling = "robust"
)

// Valid reports whether s is a known scaling (empty is treated as none).
func (s Scaling) Valid() bool {
	switch s {
	case "", ScalingNone, ScalingStandard, ScalingMinMax, ScalingRobust:
		return true
	}
	return false
}

// Feature maps a source column to a model input with encoding/scaling (docs/09).
//
// A feature is either *mapped* (Column set) or *derived* (Transform set, P-088):
// a derived feature has no single source column, its value is computed from an
// expression over other columns. Entries written before P-088 have no
// Transform and behave exactly as before.
type Feature struct {
	Column    string   `json:"column"`
	Name      string   `json:"name"`
	Role      string   `json:"role"` // numerical, categorical, datetime, boolean, text
	Encoding  Encoding `json:"encoding"`
	Scaling   Scaling  `json:"scaling"`
	Nullable  bool     `json:"nullable"`
	FillValue string   `json:"fill_value,omitempty"`
	Transform string   `json:"transform,omitempty"`
}

// IsDerived reports whether the feature is computed from a transform
// expression rather than mapped from a source column.
func (f Feature) IsDerived() bool { return strings.TrimSpace(f.Transform) != "" }

// OutputName is the column name the feature takes in the materialized output
// and in the model's feature space.
func (f Feature) OutputName() string {
	if f.Name != "" {
		return f.Name
	}
	return f.Column
}

// FeatureSet is a definition derived from a dataset version.
type FeatureSet struct {
	ID               uuid.UUID   `json:"id"`
	DatasetVersionID uuid.UUID   `json:"dataset_version_id"`
	Name             string      `json:"name"`
	Description      string      `json:"description"`
	Features         []Feature   `json:"features"`
	TargetColumn     string      `json:"target_column"`
	ProblemType      ProblemType `json:"problem_type"`
	Status           Status      `json:"status"`
	Version          int         `json:"version"`
	CreatedAt        time.Time   `json:"created_at"`
	UpdatedAt        time.Time   `json:"updated_at"`
	UpdatedBy        *uuid.UUID  `json:"updated_by,omitempty"`
	DeletedAt        *time.Time  `json:"deleted_at,omitempty"`
}

// ValidateName returns an error if name is not a valid feature set name.
func ValidateName(name string) error {
	n := strings.TrimSpace(name)
	if n == "" {
		return fmt.Errorf("name is required")
	}
	if len(n) > 128 {
		return fmt.Errorf("name must be at most 128 characters")
	}
	return nil
}

// ValidateFeatures validates the feature list: each feature is either mapped to
// a source column or derived from a transform expression, has a valid
// role/encoding/scaling, produces a unique output name, and the target column
// (if set) is not among the input features (leakage check, docs/09).
//
// Transform expressions are parsed here, so an expression using an operator or
// function outside the whitelist is rejected before it can be stored. Whether
// the columns it reads actually exist is checked separately against the
// dataset schema — see ValidateTransformColumns.
func ValidateFeatures(features []Feature, targetColumn string) error {
	if details := validateFeatures(features, targetColumn); len(details) > 0 {
		return fmt.Errorf("%s: %s", details[0].Field, details[0].Issue)
	}
	return nil
}

// validateFeatures returns one detail per field-level problem, in field order.
func validateFeatures(features []Feature, targetColumn string) []domerr.Detail {
	var details []domerr.Detail
	add := func(field, issue string) { details = append(details, domerr.Detail{Field: field, Issue: issue}) }

	seenColumn := map[string]bool{}
	seenName := map[string]bool{}
	for i, f := range features {
		field := fmt.Sprintf("features[%d]", i)
		derived := f.IsDerived()

		switch {
		case derived && strings.TrimSpace(f.Name) == "":
			add(field+".name", "name is required for a derived feature")
		case !derived && strings.TrimSpace(f.Column) == "":
			add(field+".column", "column is required unless the feature has a transform")
		}
		if derived && strings.TrimSpace(f.Column) != "" {
			add(field+".column", "a derived feature must not also map a source column")
		}
		if f.Column != "" {
			if seenColumn[f.Column] {
				add(field+".column", fmt.Sprintf("column %q is mapped more than once", f.Column))
			}
			seenColumn[f.Column] = true
		}
		if name := f.OutputName(); name != "" {
			if seenName[name] {
				add(field+".name", fmt.Sprintf("feature name %q is not unique", name))
			}
			seenName[name] = true
		}

		if f.Role == "" {
			add(field+".role", "role is required")
		} else {
			switch f.Role {
			case "numerical", "categorical", "datetime", "boolean", "text":
			default:
				add(field+".role", fmt.Sprintf("invalid role %q", f.Role))
			}
		}
		// Arithmetic and date-diff expressions always produce a number, so a
		// derived feature declared as anything else would silently mislabel
		// its own encoding downstream.
		if derived && f.Role != "" && f.Role != "numerical" {
			add(field+".role", "a derived feature must have role \"numerical\"")
		}
		if !f.Encoding.Valid() {
			add(field+".encoding", "invalid encoding")
		}
		if !f.Scaling.Valid() {
			add(field+".scaling", "invalid scaling")
		}
		if derived {
			if _, err := ParseExpression(f.Transform); err != nil {
				add(field+".transform", err.Error())
			}
		}
	}
	if targetColumn != "" && seenColumn[targetColumn] {
		add("target_column", fmt.Sprintf("target column %q must not appear among input features (leakage)", targetColumn))
	}
	return details
}

// ValidateTransformColumns checks that every column read by a transform
// expression exists in the dataset version's schema and is not the target
// column (a derived feature that reads the target is leakage by another name).
// schema is the set of column names in the source dataset version.
func ValidateTransformColumns(features []Feature, targetColumn string, schema map[string]bool) []domerr.Detail {
	var details []domerr.Detail
	for i, f := range features {
		if !f.IsDerived() {
			continue
		}
		expr, err := ParseExpression(f.Transform)
		if err != nil {
			continue // already reported by validateFeatures
		}
		field := fmt.Sprintf("features[%d].transform", i)
		for _, col := range expr.Columns() {
			if !schema[col] {
				details = append(details, domerr.Detail{
					Field: field,
					Issue: fmt.Sprintf("source column %q does not exist in the dataset version schema", col),
				})
				continue
			}
			if targetColumn != "" && col == targetColumn {
				details = append(details, domerr.Detail{
					Field: field,
					Issue: fmt.Sprintf("source column %q is the target column (leakage)", col),
				})
			}
		}
	}
	return details
}

// CreateInput is the validated input for creating a feature set.
type CreateInput struct {
	DatasetID        uuid.UUID
	DatasetVersionID uuid.UUID
	Name             string
	Description      string
	Features         []Feature
	TargetColumn     string
	ProblemType      ProblemType
}

// UpdateInput is the partial-update input. Nil fields are untouched.
type UpdateInput struct {
	Name         *string
	Description  *string
	Features     *[]Feature
	TargetColumn *string
	ProblemType  *ProblemType
	Status       *Status
}

// ListParams controls pagination and optional filtering of feature set lists.
type ListParams struct {
	DatasetID        uuid.UUID
	DatasetVersionID uuid.UUID // optional; empty means all versions of the dataset
	Page             int
	PageSize         int
}

// Normalize applies defaults and clamps bounds.
func (p *ListParams) Normalize() {
	if p.Page < 1 {
		p.Page = 1
	}
	if p.PageSize < 1 {
		p.PageSize = 20
	}
	if p.PageSize > 100 {
		p.PageSize = 100
	}
}

// Offset returns the SQL offset for the normalized page.
func (p ListParams) Offset() int { return (p.Page - 1) * p.PageSize }

// MarshalableFeatures is a helper for jsonb round-trip.
func MarshalableFeatures(f []Feature) ([]byte, error) {
	b, err := json.Marshal(f)
	if err != nil {
		return nil, fmt.Errorf("feature_engineering: marshal features: %w", err)
	}
	if len(b) == 0 {
		b = []byte("[]")
	}
	return b, nil
}
