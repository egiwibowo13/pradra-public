// Package onboarding seeds a new user's default workspace with sample AI
// Solutions, Datasets, Capabilities, and materialized Feature Sets (P-018), so
// a freshly registered user lands on a populated, business-first workspace
// instead of an empty CRUD shell.
//
// The module imports no other domain module. Following the structural-typing
// pattern used by P-148 (secretstore) and P-190 (subscription), it declares
// small port interfaces satisfied by thin adapters in cmd/aiforge/main.go over
// the real ai_solution / ai_capability / dataset / feature_engineering
// services. The DTOs crossing those ports (AcceptanceRule, FeatureSpec) are
// primitive mirrors of the corresponding domain types; the adapters translate.
//
// See plans/P-018-onboarding-templates.md.
package onboarding

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
)

// AcceptanceRule is a primitive mirror of ai_capability.AcceptanceRule: one
// metric threshold that gates publishing a model (P-051), declared here so the
// seeder can preset a template's acceptance criteria without importing the
// capability module.
type AcceptanceRule struct {
	Metric    string
	Operator  string
	Threshold float64
}

// FeatureSpec is a primitive mirror of feature_engineering.Feature. A feature
// is either mapped (Column set) or derived (Transform set, P-088); a derived
// feature has role "numerical" and no source column.
type FeatureSpec struct {
	Column    string
	Name      string
	Role      string
	Encoding  string
	Scaling   string
	Nullable  bool
	FillValue string
	Transform string
}

// SolutionCreator creates sample solutions.
type SolutionCreator interface {
	// CreateSample creates a draft, is_sample solution and returns its id.
	CreateSample(ctx context.Context, workspaceID uuid.UUID, name, description, businessDomain string, createdBy uuid.UUID) (uuid.UUID, error)
}

// SeedResult holds the ids created for one seeded template, so the caller can
// deep-link the guided-tour checklist straight at the seeded resources.
type SeedResult struct {
	SolutionID   uuid.UUID
	CapabilityID uuid.UUID
	DatasetID    uuid.UUID
	FeatureSetID uuid.UUID
}

// CapabilityCreator creates a sample capability with a preset contract and
// acceptance criteria.
type CapabilityCreator interface {
	CreateSample(ctx context.Context, solutionID uuid.UUID, name, description, capType string, inputSchema, outputSchema map[string]any, criteria []AcceptanceRule) (uuid.UUID, error)
}

// DatasetIngestor ingests a CSV as a validated, versioned is_sample dataset.
type DatasetIngestor interface {
	// IngestSample stages, validates, and freezes v1 from content, returning the
	// dataset id and its v1 version id.
	IngestSample(ctx context.Context, workspaceID uuid.UUID, name, description, filename string, content []byte, createdBy uuid.UUID) (datasetID, versionID uuid.UUID, err error)
}

// FeatureSetCreator defines a feature set over a dataset version and
// materializes its first version, so the capability is one click from training.
type FeatureSetCreator interface {
	CreateAndMaterialize(ctx context.Context, datasetID, datasetVersionID uuid.UUID, name, description string, features []FeatureSpec, targetColumn, problemType string, createdBy uuid.UUID) (featureSetID, versionID uuid.UUID, err error)
}

// Seeder wires the four ports and performs the idempotent, best-effort seed.
type Seeder struct {
	solutions    SolutionCreator
	capabilities CapabilityCreator
	datasets     DatasetIngestor
	featureSets  FeatureSetCreator
	log          *slog.Logger
}

// NewSeeder builds a Seeder over the four ports.
func NewSeeder(sol SolutionCreator, cap CapabilityCreator, ds DatasetIngestor, fs FeatureSetCreator) *Seeder {
	return &Seeder{solutions: sol, capabilities: cap, datasets: ds, featureSets: fs, log: slog.Default()}
}

// SetLogger overrides the default logger.
func (s *Seeder) SetLogger(l *slog.Logger) {
	if l != nil {
		s.log = l
	}
}

// SeedTemplate provisions exactly one template (chosen by key) into workspaceID
// on behalf of userID, and returns the ids it created so the caller can record
// and deep-link them. Unknown key → error (mapped to 422 by the caller). This
// runs synchronously behind the picker's progress dialog (P-018 rework D2):
// idempotency is the caller's responsibility (the user service short-circuits
// when onboarding_state already records a chosen template).
func (s *Seeder) SeedTemplate(ctx context.Context, workspaceID, userID uuid.UUID, key string) (SeedResult, error) {
	if workspaceID == (uuid.UUID{}) {
		return SeedResult{}, fmt.Errorf("onboarding: workspace_id is required")
	}
	t, ok := TemplateByKey(key)
	if !ok {
		return SeedResult{}, fmt.Errorf("onboarding: unknown template %q", key)
	}
	res, err := s.seedOne(ctx, workspaceID, userID, t)
	if err != nil {
		s.log.Warn("onboarding: sample template seed failed",
			"template", t.Key, "workspace_id", workspaceID, "err", err)
		return SeedResult{}, err
	}
	s.log.Info("onboarding: seeded sample template",
		"template", t.Key, "workspace_id", workspaceID, "solution_id", res.SolutionID)
	return res, nil
}

// seedOne provisions a single template in the required order: solution →
// capability → dataset (ingest) → feature set (define + materialize v1),
// returning the ids created along the way.
func (s *Seeder) seedOne(ctx context.Context, workspaceID, userID uuid.UUID, t Template) (SeedResult, error) {
	var res SeedResult
	solID, err := s.solutions.CreateSample(ctx, workspaceID, t.SolutionName, t.SolutionDescription, t.BusinessDomain, userID)
	if err != nil {
		return res, fmt.Errorf("solution: %w", err)
	}
	res.SolutionID = solID
	capID, err := s.capabilities.CreateSample(ctx, solID, t.CapabilityName, t.CapabilityDescription, t.CapabilityType, t.InputSchema, t.OutputSchema, t.AcceptanceCriteria)
	if err != nil {
		return res, fmt.Errorf("capability: %w", err)
	}
	res.CapabilityID = capID
	content, err := t.CSV()
	if err != nil {
		return res, fmt.Errorf("csv: %w", err)
	}
	dsID, verID, err := s.datasets.IngestSample(ctx, workspaceID, t.DatasetName, t.DatasetDescription, t.CSVFile, content, userID)
	if err != nil {
		return res, fmt.Errorf("dataset: %w", err)
	}
	res.DatasetID = dsID
	fsID, _, err := s.featureSets.CreateAndMaterialize(ctx, dsID, verID, t.FeatureSetName, t.FeatureSetDescription, t.Features, t.TargetColumn, t.ProblemType, userID)
	if err != nil {
		return res, fmt.Errorf("feature set: %w", err)
	}
	res.FeatureSetID = fsID
	return res, nil
}
