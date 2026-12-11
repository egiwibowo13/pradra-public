// Package model_registry implements the model registry: candidate model
// registration, published versions, active model promotion, and rollback.
// Candidate registration arrives in P-044; the full registry (staging/
// production/archived promotion) arrives in P-052.
//
// See docs/13-model-registry.md and plans/P-044-candidate-model-registration.md.
package model_registry

import (
	"time"

	"github.com/google/uuid"
)

// Stage is where a model version sits in the registry lifecycle.
type Stage string

const (
	StageCandidate  Stage = "candidate"
	StageStaging    Stage = "staging"
	StageProduction Stage = "production"
	StageArchived   Stage = "archived"
)

// Model is a single registered model version, versioned per (workspace_id,
// name) and linked to the experiment and feature set version it came from.
type Model struct {
	ID                  uuid.UUID  `json:"id"`
	WorkspaceID         uuid.UUID  `json:"workspace_id"`
	Name                string     `json:"name"`
	Version             int        `json:"version"`
	Stage               Stage      `json:"stage"`
	ExperimentID        uuid.UUID  `json:"experiment_id"`
	FeatureSetVersionID uuid.UUID  `json:"feature_set_version_id"`
	Algorithm           string     `json:"algorithm"`
	ArtifactRef         string     `json:"artifact_ref"`
	CreatedBy           *uuid.UUID `json:"created_by,omitempty"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

// RegisterCandidateInput is the input for registering a candidate model from
// a succeeded experiment. Algorithm, FeatureSetVersionID, and ArtifactRef are
// resolved by the service from the experiment record and filled in before
// the repository call — callers only need to set WorkspaceID, Name,
// ExperimentID, and CreatedBy.
type RegisterCandidateInput struct {
	WorkspaceID         uuid.UUID
	Name                string
	ExperimentID        uuid.UUID
	FeatureSetVersionID uuid.UUID
	Algorithm           string
	ArtifactRef         string
	CreatedBy           *uuid.UUID
}

// ListParams controls pagination and optional filtering.
type ListParams struct {
	WorkspaceID uuid.UUID
	Name        string
	Stage       Stage
	Algorithm   string
	Page        int
	PageSize    int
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
