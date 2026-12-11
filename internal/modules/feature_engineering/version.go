package feature_engineering

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/google/uuid"
)

// FeatureSetVersion is an immutable materialization of a feature set definition
// into a model-ready output (P-034). It records lineage to the source dataset
// version and the feature set definition snapshot at freeze time.
type FeatureSetVersion struct {
	ID               uuid.UUID      `json:"id"`
	FeatureSetID     uuid.UUID      `json:"feature_set_id"`
	VersionNumber    int            `json:"version_number"`
	DatasetVersionID uuid.UUID      `json:"dataset_version_id"`
	StorageKey       string         `json:"storage_key"`
	RowCount         int64          `json:"row_count"`
	SizeBytes        int64          `json:"size_bytes"`
	ConfigSnapshot   map[string]any `json:"config_snapshot"`
	// TransformProgram is the compiled derived-feature program (P-088), empty
	// when the feature set defines no transforms. ReferenceTime is the instant
	// frozen into the materialized CSV.
	TransformProgram map[string]any `json:"transform_program,omitempty"`
	ReferenceTime    *time.Time     `json:"reference_time,omitempty"`
	CreatedBy        *uuid.UUID     `json:"created_by,omitempty"`
	CreatedAt        time.Time      `json:"created_at"`
}

// FeatureSetVersionListParams filters version listings. FeatureSetID is
// required — versions are always scoped to a feature set.
type FeatureSetVersionListParams struct {
	FeatureSetID uuid.UUID
	Page         int
	PageSize     int
}

// Normalize applies defaults and clamps bounds.
func (p *FeatureSetVersionListParams) Normalize() {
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
func (p FeatureSetVersionListParams) Offset() int { return (p.Page - 1) * p.PageSize }

// CreateVersionInput is the validated input for freezing a feature set version.
type CreateVersionInput struct {
	FeatureSetID uuid.UUID
	CreatedBy    *uuid.UUID
}

// Storage is the object-storage abstraction used by the feature engineering
// module to materialize feature set versions. The concrete implementation is
// internal/pkg/storage.Client.
type Storage interface {
	Put(ctx context.Context, key, contentType string, r io.Reader) error
	Get(ctx context.Context, key string) (io.ReadCloser, error)
	Delete(ctx context.Context, key string) error
}

// versionStorageKey builds the immutable storage key for a materialized
// feature set version: feature-sets/{feature_set_id}/v{n}/features.csv.
func versionStorageKey(featureSetID uuid.UUID, number int) string {
	return fmt.Sprintf("feature-sets/%s/v%d/features.csv", featureSetID, number)
}

// configSnapshot builds the jsonb snapshot of a feature set definition stored
// with each version for reproduction.
func configSnapshot(fs *FeatureSet) (map[string]any, error) {
	b, err := json.Marshal(fs)
	if err != nil {
		return nil, fmt.Errorf("feature_engineering: marshal config snapshot: %w", err)
	}
	m := map[string]any{}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("feature_engineering: unmarshal config snapshot: %w", err)
	}
	return m, nil
}
