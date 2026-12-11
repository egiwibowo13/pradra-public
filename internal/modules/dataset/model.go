// Package dataset implements the dataset module: upload, validation,
// statistics, and versioning of training data (P-030 through P-032).
//
// See docs/08-dataset-management.md, docs/24-storage-design.md, and
// plans/P-030-dataset-upload.md.
package dataset

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Source identifies how a dataset entered the platform (docs/08).
type Source string

const (
	SourceUpload    Source = "upload"
	SourceConnector Source = "connector"
	SourceGenerated Source = "generated"
)

// Valid reports whether s is a known source.
func (s Source) Valid() bool {
	switch s {
	case SourceUpload, SourceConnector, SourceGenerated:
		return true
	}
	return false
}

// Status is the lifecycle state of a dataset family (docs/08).
type Status string

const (
	// StatusUploaded means the file is staged but not yet validated.
	StatusUploaded Status = "uploaded"
	// StatusValidating means a validation/profile job is in progress (P-031).
	StatusValidating Status = "validating"
	// StatusValidated means validation passed and the dataset is usable.
	StatusValidated Status = "validated"
	// StatusFailed means validation failed; no version is committed (P-031).
	StatusFailed Status = "failed"
	// StatusDeprecated discourages new use (docs/08 deprecation).
	StatusDeprecated Status = "deprecated"
)

// Valid reports whether s is a known status.
func (s Status) Valid() bool {
	switch s {
	case StatusUploaded, StatusValidating, StatusValidated, StatusFailed, StatusDeprecated:
		return true
	}
	return false
}

// Column describes a single inferred column in a dataset schema snapshot.
type Column struct {
	Name string `json:"name"`
	Type string `json:"type"` // string, number, boolean, datetime
}

// Dataset is the family record for a versioned collection of training data.
type Dataset struct {
	ID             uuid.UUID      `json:"id"`
	WorkspaceID    uuid.UUID      `json:"workspace_id"`
	Name           string         `json:"name"`
	Description    string         `json:"description"`
	Source         Source         `json:"source"`
	Status         Status         `json:"status"`
	StorageKey     string         `json:"storage_key"`
	Format         string         `json:"format"`
	SizeBytes      int64          `json:"size_bytes"`
	RowCount       int64          `json:"row_count"`
	SchemaSnapshot []Column       `json:"schema_snapshot"`
	Statistics     map[string]any `json:"statistics"`
	Validation     map[string]any `json:"validation"`
	// IsSample marks a seeded onboarding template dataset (P-018): the FE badges
	// it, and it is exempt from any future dataset quota. Set only by the seeder.
	IsSample  bool       `json:"is_sample"`
	CreatedBy *uuid.UUID `json:"created_by,omitempty"`
	Version   int        `json:"version"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	UpdatedBy *uuid.UUID `json:"updated_by,omitempty"`
	DeletedAt *time.Time `json:"deleted_at,omitempty"`
}

// ValidateName returns an error if name is not a valid dataset name.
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

// ValidateJSON returns an error if v cannot be marshalled to JSON.
func ValidateJSON(v any) error {
	if _, err := json.Marshal(v); err != nil {
		return fmt.Errorf("invalid json: %w", err)
	}
	return nil
}

// UploadInput is the validated input for staging a dataset upload.
type UploadInput struct {
	WorkspaceID uuid.UUID
	Name        string
	Description string
	Source      Source
	Format      string
	StorageKey  string
	SizeBytes   int64
	CreatedBy   *uuid.UUID
	// IsSample is set only by the onboarding seeder (P-018); the public upload
	// path never populates it.
	IsSample bool
}

// IngestInput drives Service.Ingest, the path a connector sync (P-085) uses to
// turn a freshly pulled CSV into a dataset version. When DatasetID is nil a new
// dataset family is created (its name is Name); otherwise a new immutable
// version is appended to the existing family, which is what lets a scheduled
// connector build one dataset with a growing version history rather than a new
// dataset per pull.
type IngestInput struct {
	WorkspaceID uuid.UUID
	DatasetID   *uuid.UUID
	Name        string
	Description string
	CreatedBy   *uuid.UUID
	// IsSample flags a seeded onboarding dataset (P-018), propagated onto the
	// new family. Only the seeder sets it.
	IsSample bool
}

// ListParams controls pagination and optional filtering of dataset lists.
// WorkspaceID is required — datasets are always workspace-scoped.
type ListParams struct {
	WorkspaceID uuid.UUID
	Page        int
	PageSize    int
	Status      Status // empty means all non-deleted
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
