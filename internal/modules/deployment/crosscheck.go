package deployment

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	"github.com/aiforge/aiforge/internal/modules/feature_engineering"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// FeatureSetVersionSource resolves the frozen derived-feature program of the
// feature set version a model was trained on (P-088). Implemented by an adapter
// over the feature engineering service in cmd/aiforge, keeping the modules
// decoupled — the same pattern as training's VersionResolver.
type FeatureSetVersionSource interface {
	TransformProgram(ctx context.Context, fsvID uuid.UUID) (map[string]any, error)
}

// SetFeatureSetVersionSource wires the derived-feature lookup used by the
// contract cross-check (P-089). When nil the check is skipped, which is what
// tests exercising the plain lifecycle rely on.
func (s *Service) SetFeatureSetVersionSource(f FeatureSetVersionSource) { s.featureSets = f }

// crossCheckContract verifies that the capability's input contract declares
// every source column the model's derived features read.
//
// Why this must block a deployment rather than warn: the prediction validator
// ignores fields a contract does not declare, and the runtime treats a missing
// source column as a null, so the derived feature quietly falls back to its
// fill value. The endpoint would be healthy, the latency and error metrics
// clean, and the model would serve a feature that is constant for every
// request. Nothing surfaces that except drift detection (P-082), months later.
//
// A column may be declared optional only when every derived feature reading it
// is nullable; otherwise a caller omitting it walks straight into the same
// silent fallback.
func (s *Service) crossCheckContract(ctx context.Context, capabilityID, featureSetVersionID uuid.UUID) error {
	if s.featureSets == nil || s.caps == nil || featureSetVersionID == (uuid.UUID{}) {
		return nil
	}
	raw, err := s.featureSets.TransformProgram(ctx, featureSetVersionID)
	if err != nil {
		return err
	}
	program, err := feature_engineering.DecodeProgram(raw)
	if err != nil {
		return err
	}
	if program.IsEmpty() {
		return nil // no derived features: nothing to cross-check
	}

	cap, err := s.caps.Get(ctx, capabilityID)
	if err != nil {
		return err
	}
	declared := map[string]ai_capability.ContractField{}
	for _, f := range ai_capability.InputFields(cap.InputSchema) {
		declared[f.Name] = f
	}

	requirements := program.ColumnRequirements()
	var details []domerr.Detail
	for _, col := range program.Columns() {
		field, ok := declared[col]
		if !ok {
			details = append(details, domerr.Detail{
				Field: "input_schema.inputs",
				Issue: fmt.Sprintf(
					"derived feature reads source column %q, but the capability contract does not declare it; "+
						"predictions would silently fall back to its fill value", col),
			})
			continue
		}
		if requirements[col] && !field.Required {
			details = append(details, domerr.Detail{
				Field: "input_schema.inputs." + col,
				Issue: fmt.Sprintf(
					"source column %q feeds a non-nullable derived feature, so it must be declared required", col),
			})
		}
	}
	if len(details) > 0 {
		return domerr.NewWithDetails(domerr.CodeInvalidInput,
			"capability contract does not satisfy its feature set's derived features", details...)
	}
	return nil
}
