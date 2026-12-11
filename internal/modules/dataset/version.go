package dataset

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// Version is an immutable snapshot of a dataset family at freeze time (P-032).
// Once created it cannot be modified or deleted (enforced by a DB trigger).
type Version struct {
	ID             uuid.UUID  `json:"id"`
	DatasetID      uuid.UUID  `json:"dataset_id"`
	VersionNumber  int        `json:"version_number"`
	StorageKey     string     `json:"storage_key"`
	SchemaSnapshot []Column   `json:"schema_snapshot"`
	RowCount       int64      `json:"row_count"`
	SizeBytes      int64      `json:"size_bytes"`
	CreatedBy      *uuid.UUID `json:"created_by,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}

// ValidateVersionNumber returns an error if n is not a positive integer.
func ValidateVersionNumber(n int) error {
	if n < 1 {
		return fmt.Errorf("version_number must be >= 1")
	}
	return nil
}

// VersionListParams filters version listings by dataset family. DatasetID is
// required — versions are always scoped to a dataset.
type VersionListParams struct {
	DatasetID uuid.UUID
	Page      int
	PageSize  int
}

// Normalize applies defaults and clamps bounds.
func (p *VersionListParams) Normalize() {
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
func (p VersionListParams) Offset() int { return (p.Page - 1) * p.PageSize }

// CreateVersionInput is the validated input for freezing a new version.
type CreateVersionInput struct {
	DatasetID uuid.UUID
	CreatedBy *uuid.UUID
}

// versionJSON is a helper for marshalling the schema snapshot column.
func versionSchemaJSON(schema []Column) ([]byte, error) {
	b, err := json.Marshal(schema)
	if err != nil {
		return nil, fmt.Errorf("dataset: marshal version schema: %w", err)
	}
	if len(b) == 0 {
		b = []byte("[]")
	}
	return b, err
}
