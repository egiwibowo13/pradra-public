package model_registry

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	"github.com/aiforge/aiforge/internal/modules/capability_binding"
	"github.com/aiforge/aiforge/internal/modules/experiment"
	"github.com/aiforge/aiforge/internal/modules/feature_engineering"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// ExperimentGetter resolves the experiment a candidate is registered from.
// Kept as an interface (rather than depending on *experiment.Service
// directly) so the repository/service pair can be tested with a fake.
type ExperimentGetter interface {
	Get(ctx context.Context, id uuid.UUID) (*experiment.Experiment, error)
}

// FeatureSetVersionGetter resolves the feature set version used for
// lineage lookups.
type FeatureSetVersionGetter interface {
	GetVersion(ctx context.Context, id uuid.UUID) (*feature_engineering.FeatureSetVersion, error)
}

// Lineage is the full chain from a registered model back to the experiment
// and feature set version that produced it.
type Lineage struct {
	Model             *Model                                 `json:"model"`
	Experiment        *experiment.Experiment                 `json:"experiment"`
	FeatureSetVersion *feature_engineering.FeatureSetVersion `json:"feature_set_version"`
}

// Service contains the business logic for the model registry.
type Service struct {
	repo     Repository
	exps     ExperimentGetter
	fsvs     FeatureSetVersionGetter
	caps     CapabilitySource
	reports  ReportSource
	bindings BindingService
}

// NewService builds a Service backed by the given repository.
func NewService(r Repository) *Service {
	return &Service{repo: r}
}

// SetExperimentGetter wires the experiment lookup used to validate and pull
// lineage when registering a candidate.
func (s *Service) SetExperimentGetter(g ExperimentGetter) { s.exps = g }

// SetFeatureSetVersionGetter wires the feature set version lookup used for
// lineage queries.
func (s *Service) SetFeatureSetVersionGetter(g FeatureSetVersionGetter) { s.fsvs = g }

// RegisterCandidate registers a candidate model version from a succeeded
// experiment. The algorithm, feature_set_version_id, and artifact_ref are
// pulled from the experiment itself so the registry stays consistent with
// what actually ran (P-044).
func (s *Service) RegisterCandidate(ctx context.Context, in RegisterCandidateInput) (*Model, error) {
	if in.WorkspaceID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "workspace_id is required")
	}
	if strings.TrimSpace(in.Name) == "" {
		return nil, domerr.New(domerr.CodeInvalidInput, "name is required")
	}
	if in.ExperimentID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "experiment_id is required")
	}
	if s.exps == nil {
		return nil, domerr.New(domerr.CodeInvalidInput, "experiment lookup not configured")
	}
	exp, err := s.exps.Get(ctx, in.ExperimentID)
	if err != nil {
		return nil, err
	}
	if exp.WorkspaceID != in.WorkspaceID {
		return nil, domerr.New(domerr.CodeInvalidInput, "experiment does not belong to workspace")
	}
	if exp.Status != experiment.StatusSucceeded {
		return nil, domerr.New(domerr.CodeInvalidInput, "only experiments with status succeeded can be registered")
	}
	if exp.ArtifactRef == "" {
		return nil, domerr.New(domerr.CodeInvalidInput, "experiment has no artifact to register")
	}
	return s.repo.Create(ctx, RegisterCandidateInput{
		WorkspaceID:         in.WorkspaceID,
		Name:                in.Name,
		ExperimentID:        in.ExperimentID,
		FeatureSetVersionID: exp.FeatureSetVersionID,
		Algorithm:           exp.Algorithm,
		ArtifactRef:         exp.ArtifactRef,
		CreatedBy:           in.CreatedBy,
	})
}

// Get returns the model with the given id.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Model, error) {
	return s.repo.GetByID(ctx, id)
}

// List returns a page of models matching the filters.
func (s *Service) List(ctx context.Context, p ListParams) ([]*Model, int, error) {
	if p.WorkspaceID == (uuid.UUID{}) {
		return nil, 0, domerr.New(domerr.CodeInvalidInput, "workspace_id is required")
	}
	return s.repo.List(ctx, p)
}

// Lineage returns the model together with the experiment and feature set
// version that produced it.
func (s *Service) Lineage(ctx context.Context, modelID uuid.UUID) (*Lineage, error) {
	m, err := s.repo.GetByID(ctx, modelID)
	if err != nil {
		return nil, err
	}
	l := &Lineage{Model: m}
	if s.exps != nil {
		exp, err := s.exps.Get(ctx, m.ExperimentID)
		if err != nil {
			return nil, err
		}
		l.Experiment = exp
	}
	if s.fsvs != nil {
		fsv, err := s.fsvs.GetVersion(ctx, m.FeatureSetVersionID)
		if err != nil {
			return nil, err
		}
		l.FeatureSetVersion = fsv
	}
	return l, nil
}

// CapabilitySource resolves the capability whose acceptance criteria gate a
// publish. Implemented by *ai_capability.Service.
type CapabilitySource interface {
	Get(ctx context.Context, id uuid.UUID) (*ai_capability.Capability, error)
}

// ReportSource returns the latest succeeded evaluation report of a model.
// Implemented by *evaluation.Service (defined here to avoid an import cycle:
// evaluation already imports model_registry).
type ReportSource interface {
	LatestSucceededReport(ctx context.Context, modelID uuid.UUID) (map[string]any, error)
}

// BindingService manages the active model version per capability (P-022).
// Implemented by *capability_binding.Service.
type BindingService interface {
	SetActive(ctx context.Context, in capability_binding.SetActiveInput) (*capability_binding.Binding, error)
	GetActive(ctx context.Context, capabilityID uuid.UUID) (*capability_binding.Binding, error)
}

// SetCapabilitySource wires the capability lookup for the acceptance gate.
func (s *Service) SetCapabilitySource(c CapabilitySource) { s.caps = c }

// SetReportSource wires the evaluation report lookup for the acceptance gate.
func (s *Service) SetReportSource(r ReportSource) { s.reports = r }

// SetBindingService wires activation to the capability binding module.
func (s *Service) SetBindingService(b BindingService) { s.bindings = b }

// AcceptanceCheck evaluates a capability's acceptance criteria against the
// model's latest succeeded evaluation report without changing any state.
// Empty criteria pass trivially; a missing report fails every rule with a
// clear reason so publish is blocked until the model is evaluated.
func (s *Service) AcceptanceCheck(ctx context.Context, modelID, capabilityID uuid.UUID) (*ai_capability.AcceptanceCheck, error) {
	if s.caps == nil {
		return nil, domerr.New(domerr.CodeInternal, "capability lookup not configured")
	}
	cap, err := s.caps.Get(ctx, capabilityID)
	if err != nil {
		return nil, err
	}
	if cap.AcceptanceCriteria.IsEmpty() {
		return &ai_capability.AcceptanceCheck{Passed: true}, nil
	}
	if s.reports == nil {
		return nil, domerr.New(domerr.CodeInternal, "evaluation report lookup not configured")
	}
	metrics := map[string]any{}
	report, err := s.reports.LatestSucceededReport(ctx, modelID)
	switch {
	case err == nil:
		if m, ok := report["metrics"].(map[string]any); ok {
			metrics = m
		}
	case domerr.As(err) != nil && domerr.As(err).Code == domerr.CodeNotFound:
		// No succeeded evaluation yet: every rule fails against empty metrics.
	default:
		return nil, err
	}
	check := cap.AcceptanceCriteria.Check(metrics)
	return &check, nil
}

// PublishResult carries the promoted model plus the gate outcome so callers
// can show the green/ok state of the acceptance check.
type PublishResult struct {
	Model           *Model                         `json:"model"`
	AcceptanceCheck *ai_capability.AcceptanceCheck `json:"acceptance_check,omitempty"`
}

// Publish promotes a model one stage up the ladder (candidate → staging →
// production). When capabilityID is set and the capability has acceptance
// criteria, the gate must pass or the publish is blocked with the failing
// reasons (P-051). Each successful publish records a promotion row.
func (s *Service) Publish(ctx context.Context, modelID uuid.UUID, capabilityID *uuid.UUID, createdBy *uuid.UUID) (*PublishResult, error) {
	m, err := s.repo.GetByID(ctx, modelID)
	if err != nil {
		return nil, err
	}
	target, err := publishTarget(m.Stage)
	if err != nil {
		return nil, err
	}
	result := &PublishResult{}
	detail := map[string]any{}
	if capabilityID != nil && *capabilityID != (uuid.UUID{}) {
		check, err := s.AcceptanceCheck(ctx, modelID, *capabilityID)
		if err != nil {
			return nil, err
		}
		result.AcceptanceCheck = check
		detail["acceptance_check"] = check
		if !check.Passed {
			reason := check.FailureReason()
			if reason == "" {
				reason = "acceptance criteria not met"
			}
			return result, domerr.New(domerr.CodeInvalidInput, "publish blocked by acceptance criteria: "+reason)
		}
	}
	updated, err := s.repo.UpdateStage(ctx, modelID, m.Stage, target)
	if err != nil {
		return nil, err
	}
	result.Model = updated
	if _, err := s.repo.CreatePromotion(ctx, PromotionInput{
		ModelID: modelID, WorkspaceID: m.WorkspaceID, Action: ActionPublish,
		FromStage: m.Stage, ToStage: target, CapabilityID: capabilityID,
		Detail: detail, CreatedBy: createdBy,
	}); err != nil {
		return nil, err
	}
	return result, nil
}

// Activate makes the model the active version for a capability. The model
// must be in production; the previously active model (if different) is
// automatically archived (docs/13: one active version per capability).
func (s *Service) Activate(ctx context.Context, modelID, capabilityID uuid.UUID, createdBy *uuid.UUID) (*capability_binding.Binding, error) {
	if s.bindings == nil {
		return nil, domerr.New(domerr.CodeInternal, "binding service not configured")
	}
	m, err := s.repo.GetByID(ctx, modelID)
	if err != nil {
		return nil, err
	}
	if m.Stage != StageProduction {
		return nil, domerr.New(domerr.CodeInvalidInput,
			"only production models can be activated (current stage: "+string(m.Stage)+"); publish first")
	}
	var prevModelID *uuid.UUID
	if prev, err := s.bindings.GetActive(ctx, capabilityID); err == nil && prev.ModelVersionID != modelID {
		id := prev.ModelVersionID
		prevModelID = &id
	}
	binding, err := s.bindings.SetActive(ctx, capability_binding.SetActiveInput{
		CapabilityID: capabilityID, ModelVersionID: modelID,
		Note: "activated via model registry",
	})
	if err != nil {
		return nil, err
	}
	if _, err := s.repo.CreatePromotion(ctx, PromotionInput{
		ModelID: modelID, WorkspaceID: m.WorkspaceID, Action: ActionActivate,
		FromStage: m.Stage, ToStage: m.Stage, CapabilityID: &capabilityID,
		CreatedBy: createdBy,
	}); err != nil {
		return nil, err
	}
	if prevModelID != nil {
		if err := s.archiveReplaced(ctx, *prevModelID, capabilityID, createdBy); err != nil {
			return nil, err
		}
	}
	return binding, nil
}

// archiveReplaced archives the model that was previously active for the
// capability. Non-production stages are left untouched.
func (s *Service) archiveReplaced(ctx context.Context, modelID, capabilityID uuid.UUID, createdBy *uuid.UUID) error {
	prev, err := s.repo.GetByID(ctx, modelID)
	if err != nil {
		de := domerr.As(err)
		if de != nil && de.Code == domerr.CodeNotFound {
			return nil // pre-P-052 bindings may reference non-registry ids
		}
		return err
	}
	if prev.Stage != StageProduction {
		return nil
	}
	if _, err := s.repo.UpdateStage(ctx, modelID, StageProduction, StageArchived); err != nil {
		return err
	}
	_, err = s.repo.CreatePromotion(ctx, PromotionInput{
		ModelID: modelID, WorkspaceID: prev.WorkspaceID, Action: ActionArchive,
		FromStage: StageProduction, ToStage: StageArchived, CapabilityID: &capabilityID,
		Detail:    map[string]any{"reason": "replaced by a newly activated version"},
		CreatedBy: createdBy,
	})
	return err
}

// Rollback re-activates the version that was active for the capability
// before the given model. The rolled-back-to model is restored to production
// if it was auto-archived; the pointer moves, history stays (docs/13).
func (s *Service) Rollback(ctx context.Context, modelID, capabilityID uuid.UUID, createdBy *uuid.UUID) (*capability_binding.Binding, error) {
	if s.bindings == nil {
		return nil, domerr.New(domerr.CodeInternal, "binding service not configured")
	}
	current, err := s.bindings.GetActive(ctx, capabilityID)
	if err != nil {
		return nil, err
	}
	if current.ModelVersionID != modelID {
		return nil, domerr.New(domerr.CodeInvalidInput, "model is not the active version for this capability")
	}
	history, err := s.repo.ListActivationsByCapability(ctx, capabilityID)
	if err != nil {
		return nil, err
	}
	var prevID uuid.UUID
	for _, p := range history {
		if p.ModelID != modelID {
			prevID = p.ModelID
			break
		}
	}
	if prevID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "no prior active version to roll back to")
	}
	prev, err := s.repo.GetByID(ctx, prevID)
	if err != nil {
		return nil, err
	}
	if prev.Stage == StageArchived {
		if _, err := s.repo.UpdateStage(ctx, prevID, StageArchived, StageProduction); err != nil {
			return nil, err
		}
	}
	binding, err := s.bindings.SetActive(ctx, capability_binding.SetActiveInput{
		CapabilityID: capabilityID, ModelVersionID: prevID,
		Note: "rollback via model registry",
	})
	if err != nil {
		return nil, err
	}
	if _, err := s.repo.CreatePromotion(ctx, PromotionInput{
		ModelID: prevID, WorkspaceID: prev.WorkspaceID, Action: ActionRollback,
		FromStage: prev.Stage, ToStage: StageProduction, CapabilityID: &capabilityID,
		Detail:    map[string]any{"rolled_back_from": modelID.String()},
		CreatedBy: createdBy,
	}); err != nil {
		return nil, err
	}
	return binding, nil
}

// Promotions returns the promotion history of a model, newest first.
func (s *Service) Promotions(ctx context.Context, modelID uuid.UUID) ([]*Promotion, error) {
	if _, err := s.repo.GetByID(ctx, modelID); err != nil {
		return nil, err
	}
	return s.repo.ListPromotionsByModel(ctx, modelID)
}
