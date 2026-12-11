package monitoring

import (
	"time"

	"github.com/google/uuid"
)

// Bin kinds. A baseline column is binned either as a numeric histogram over
// quantile edges or as a categorical frequency table.
const (
	KindNumeric     = "numeric"
	KindCategorical = "categorical"
)

// Reserved bin labels. Missing values get their own bin in both kinds so a
// change in the share of nulls is itself drift (docs/16 drift triggers), and
// categorical columns fold their long tail into __other__ so an unbounded
// cardinality column cannot blow up the baseline.
const (
	BinMissing = "__missing__"
	BinOther   = "__other__"
)

// Bin is one baseline bucket and the number of training rows that fell in it.
// For KindNumeric the interval is [Lower, Upper); a nil bound is unbounded, so
// a serving value outside the training range lands in the first or last bin
// rather than being dropped. The bounds are pointers rather than ±Inf floats
// because the baseline is stored as jsonb and encoding/json rejects infinities.
// For KindCategorical only Label is meaningful.
type Bin struct {
	Label string   `json:"label,omitempty"`
	Lower *float64 `json:"lower,omitempty"`
	Upper *float64 `json:"upper,omitempty"`
	Count int64    `json:"count"`
}

// contains reports whether v falls in [Lower, Upper), treating a nil bound as
// unbounded.
func (b Bin) contains(v float64) bool {
	if b.Lower != nil && v < *b.Lower {
		return false
	}
	if b.Upper != nil && v >= *b.Upper {
		return false
	}
	return true
}

// ColumnBaseline is the frozen training distribution of one column.
type ColumnBaseline struct {
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Bins  []Bin  `json:"bins"`
	Total int64  `json:"total"`
}

// Baseline is the training-time distribution a deployment's live traffic is
// compared against: the input columns the capability contract declares, plus
// the target column (compared against the live prediction distribution).
type Baseline struct {
	ID               uuid.UUID        `json:"id"`
	WorkspaceID      uuid.UUID        `json:"workspace_id"`
	ModelID          uuid.UUID        `json:"model_id"`
	DatasetVersionID uuid.UUID        `json:"dataset_version_id"`
	RowCount         int64            `json:"row_count"`
	Features         []ColumnBaseline `json:"features"`
	Target           *ColumnBaseline  `json:"target,omitempty"`
	CreatedAt        time.Time        `json:"created_at"`
}

// Feature returns the baseline for a named column.
func (b *Baseline) Feature(name string) (ColumnBaseline, bool) {
	for _, f := range b.Features {
		if f.Name == name {
			return f, true
		}
	}
	return ColumnBaseline{}, false
}

// Severity classifies a PSI score. The bands are the conventional PSI reading
// and line up with the docs/16 alert example (dataset_drift_score > 0.2).
type Severity string

const (
	SeverityLow    Severity = "low"
	SeverityMedium Severity = "medium"
	SeverityHigh   Severity = "high"
)

// severityFor maps a PSI score onto a severity band.
func severityFor(psi float64) Severity {
	switch {
	case psi >= 0.2:
		return SeverityHigh
	case psi >= 0.1:
		return SeverityMedium
	default:
		return SeverityLow
	}
}

// RunStatus is the outcome of one drift evaluation.
type RunStatus string

const (
	// RunSucceeded means scores were computed against the baseline.
	RunSucceeded RunStatus = "succeeded"
	// RunSkipped means the window held too few live predictions to compare.
	// A skipped run is recorded, not silently dropped: "no drift reported"
	// and "drift never evaluated" must be distinguishable after the fact.
	RunSkipped RunStatus = "skipped"
	// RunFailed means the baseline or the live sample could not be read.
	RunFailed RunStatus = "failed"
)

// FeatureDrift is the per-feature result of one drift run.
type FeatureDrift struct {
	Name     string   `json:"name"`
	Kind     string   `json:"kind"`
	PSI      float64  `json:"psi"`
	KL       float64  `json:"kl"`
	Severity Severity `json:"severity"`
}

// DriftRun is one drift evaluation of one deployment over one time window.
type DriftRun struct {
	ID           uuid.UUID `json:"id"`
	WorkspaceID  uuid.UUID `json:"workspace_id"`
	DeploymentID uuid.UUID `json:"deployment_id"`
	ModelID      uuid.UUID `json:"model_id"`
	Status       RunStatus `json:"status"`
	WindowStart  time.Time `json:"window_start"`
	WindowEnd    time.Time `json:"window_end"`
	SampleCount  int       `json:"sample_count"`

	// DatasetDriftScore is the max, not the mean, of the per-feature PSI:
	// averaging over many stable features hides the one that collapsed.
	DatasetDriftScore float64 `json:"dataset_drift_score"`

	// PredictionDriftScore is the PSI of the live prediction distribution
	// against the training target distribution (model drift). Nil when the
	// feature set declares no target column or no prediction could be read.
	PredictionDriftScore *float64 `json:"prediction_drift_score,omitempty"`

	Severity  Severity       `json:"severity"`
	Features  []FeatureDrift `json:"features"`
	Error     string         `json:"error,omitempty"`
	CreatedAt time.Time      `json:"created_at"`
}

// DriftSample is one served prediction reduced to what drift detection needs:
// the request inputs and the response outputs. Declared here rather than
// imported from the prediction module so monitoring does not depend on it —
// an adapter in cmd/aiforge converts prediction history events into samples.
type DriftSample struct {
	Inputs  map[string]any
	Outputs map[string]any
}

// DeploymentRef is the slice of a deployment drift detection needs.
type DeploymentRef struct {
	ID           uuid.UUID
	WorkspaceID  uuid.UUID
	CapabilityID uuid.UUID
	ModelID      uuid.UUID
}

// BaselineSourceRef locates the training data a baseline is built from: the
// immutable dataset version behind the model's feature set version.
type BaselineSourceRef struct {
	DatasetVersionID uuid.UUID
	SourceKey        string
	TargetColumn     string
}

// DriftRunListParams paginates a deployment's drift run history.
type DriftRunListParams struct {
	DeploymentID uuid.UUID
	Page         int
	PageSize     int
}

// Normalize applies defaults and clamps bounds.
func (p *DriftRunListParams) Normalize() {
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
func (p DriftRunListParams) Offset() int { return (p.Page - 1) * p.PageSize }
