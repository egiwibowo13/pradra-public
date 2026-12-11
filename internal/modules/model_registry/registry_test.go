package model_registry

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
	"github.com/aiforge/aiforge/internal/modules/capability_binding"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

type fakeCapSource struct {
	caps map[uuid.UUID]*ai_capability.Capability
}

func (f *fakeCapSource) Get(_ context.Context, id uuid.UUID) (*ai_capability.Capability, error) {
	c, ok := f.caps[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "capability not found")
	}
	return c, nil
}

type fakeReportSource struct {
	reports map[uuid.UUID]map[string]any
}

func (f *fakeReportSource) LatestSucceededReport(_ context.Context, modelID uuid.UUID) (map[string]any, error) {
	r, ok := f.reports[modelID]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "no succeeded evaluation for this model")
	}
	return r, nil
}

type fakeBindings struct {
	active map[uuid.UUID]*capability_binding.Binding
}

func newFakeBindings() *fakeBindings {
	return &fakeBindings{active: map[uuid.UUID]*capability_binding.Binding{}}
}

func (f *fakeBindings) SetActive(_ context.Context, in capability_binding.SetActiveInput) (*capability_binding.Binding, error) {
	b := &capability_binding.Binding{
		ID: uuid.New(), CapabilityID: in.CapabilityID, ModelVersionID: in.ModelVersionID,
		Active: true, Note: in.Note, Version: 1, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	f.active[in.CapabilityID] = b
	return b, nil
}

func (f *fakeBindings) GetActive(_ context.Context, capabilityID uuid.UUID) (*capability_binding.Binding, error) {
	b, ok := f.active[capabilityID]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "no active binding")
	}
	return b, nil
}

type registryFixture struct {
	svc      *Service
	repo     *fakeRepo
	caps     *fakeCapSource
	reports  *fakeReportSource
	bindings *fakeBindings
	wsID     uuid.UUID
}

func newRegistryFixture() *registryFixture {
	repo := newFakeRepo()
	caps := &fakeCapSource{caps: map[uuid.UUID]*ai_capability.Capability{}}
	reports := &fakeReportSource{reports: map[uuid.UUID]map[string]any{}}
	bindings := newFakeBindings()
	svc := NewService(repo)
	svc.SetCapabilitySource(caps)
	svc.SetReportSource(reports)
	svc.SetBindingService(bindings)
	return &registryFixture{svc: svc, repo: repo, caps: caps, reports: reports,
		bindings: bindings, wsID: uuid.New()}
}

func (fx *registryFixture) newModel(t *testing.T, stage Stage) *Model {
	t.Helper()
	m, err := fx.repo.Create(context.Background(), RegisterCandidateInput{
		WorkspaceID: fx.wsID, Name: "churn", ExperimentID: uuid.New(),
		FeatureSetVersionID: uuid.New(), Algorithm: "rf", ArtifactRef: "models/a.bin",
	})
	if err != nil {
		t.Fatalf("create model: %v", err)
	}
	fx.repo.items[m.ID].Stage = stage
	m.Stage = stage
	return m
}

func (fx *registryFixture) newCapability(criteria ai_capability.AcceptanceCriteria) uuid.UUID {
	id := uuid.New()
	fx.caps.caps[id] = &ai_capability.Capability{ID: id, AcceptanceCriteria: criteria}
	return id
}

func TestPublishLadder(t *testing.T) {
	fx := newRegistryFixture()
	ctx := context.Background()
	m := fx.newModel(t, StageCandidate)

	res, err := fx.svc.Publish(ctx, m.ID, nil, nil)
	if err != nil {
		t.Fatalf("publish to staging: %v", err)
	}
	if res.Model.Stage != StageStaging {
		t.Fatalf("stage = %s, want staging", res.Model.Stage)
	}
	res, err = fx.svc.Publish(ctx, m.ID, nil, nil)
	if err != nil {
		t.Fatalf("publish to production: %v", err)
	}
	if res.Model.Stage != StageProduction {
		t.Fatalf("stage = %s, want production", res.Model.Stage)
	}
	if _, err := fx.svc.Publish(ctx, m.ID, nil, nil); err == nil {
		t.Fatalf("publishing a production model should fail")
	}

	promos, err := fx.svc.Promotions(ctx, m.ID)
	if err != nil {
		t.Fatalf("promotions: %v", err)
	}
	if len(promos) != 2 || promos[0].Action != ActionPublish {
		t.Fatalf("expected 2 publish promotions, got %+v", promos)
	}
}

func TestPublishGatePasses(t *testing.T) {
	fx := newRegistryFixture()
	ctx := context.Background()
	m := fx.newModel(t, StageCandidate)
	capID := fx.newCapability(ai_capability.AcceptanceCriteria{Rules: []ai_capability.AcceptanceRule{
		{Metric: "accuracy", Operator: ai_capability.OpGTE, Threshold: 0.8},
	}})
	fx.reports.reports[m.ID] = map[string]any{"metrics": map[string]any{"accuracy": 0.92}}

	res, err := fx.svc.Publish(ctx, m.ID, &capID, nil)
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	if res.Model.Stage != StageStaging {
		t.Fatalf("stage = %s", res.Model.Stage)
	}
	if res.AcceptanceCheck == nil || !res.AcceptanceCheck.Passed {
		t.Fatalf("acceptance check should pass: %+v", res.AcceptanceCheck)
	}
}

func TestPublishBlockedByGate(t *testing.T) {
	fx := newRegistryFixture()
	ctx := context.Background()
	m := fx.newModel(t, StageCandidate)
	capID := fx.newCapability(ai_capability.AcceptanceCriteria{Rules: []ai_capability.AcceptanceRule{
		{Metric: "accuracy", Operator: ai_capability.OpGTE, Threshold: 0.95},
	}})
	fx.reports.reports[m.ID] = map[string]any{"metrics": map[string]any{"accuracy": 0.90}}

	res, err := fx.svc.Publish(ctx, m.ID, &capID, nil)
	if err == nil {
		t.Fatalf("publish should be blocked")
	}
	if !strings.Contains(err.Error(), "accuracy") {
		t.Fatalf("error %q should carry the failing reason", err)
	}
	if res == nil || res.AcceptanceCheck == nil || res.AcceptanceCheck.Passed {
		t.Fatalf("failed check should be returned for display: %+v", res)
	}
	if fx.repo.items[m.ID].Stage != StageCandidate {
		t.Fatalf("stage must not change on a blocked publish")
	}
}

func TestPublishBlockedWithoutEvaluation(t *testing.T) {
	fx := newRegistryFixture()
	ctx := context.Background()
	m := fx.newModel(t, StageCandidate)
	capID := fx.newCapability(ai_capability.AcceptanceCriteria{Rules: []ai_capability.AcceptanceRule{
		{Metric: "accuracy", Operator: ai_capability.OpGTE, Threshold: 0.5},
	}})

	_, err := fx.svc.Publish(ctx, m.ID, &capID, nil)
	if err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("publish without evaluation should fail with a missing-metric reason, got %v", err)
	}
}

func TestPublishEmptyCriteriaPasses(t *testing.T) {
	fx := newRegistryFixture()
	ctx := context.Background()
	m := fx.newModel(t, StageCandidate)
	capID := fx.newCapability(ai_capability.AcceptanceCriteria{})

	res, err := fx.svc.Publish(ctx, m.ID, &capID, nil)
	if err != nil {
		t.Fatalf("publish with empty criteria should pass: %v", err)
	}
	if res.AcceptanceCheck == nil || !res.AcceptanceCheck.Passed {
		t.Fatalf("check should be a trivial pass: %+v", res.AcceptanceCheck)
	}
}

func TestActivateRequiresProduction(t *testing.T) {
	fx := newRegistryFixture()
	ctx := context.Background()
	m := fx.newModel(t, StageStaging)
	capID := fx.newCapability(ai_capability.AcceptanceCriteria{})

	if _, err := fx.svc.Activate(ctx, m.ID, capID, nil); err == nil {
		t.Fatalf("activating a staging model should fail")
	}
}

func TestActivateSetsBindingAndArchivesPrevious(t *testing.T) {
	fx := newRegistryFixture()
	ctx := context.Background()
	capID := fx.newCapability(ai_capability.AcceptanceCriteria{})
	m1 := fx.newModel(t, StageProduction)
	m2 := fx.newModel(t, StageProduction)

	if _, err := fx.svc.Activate(ctx, m1.ID, capID, nil); err != nil {
		t.Fatalf("activate m1: %v", err)
	}
	binding, err := fx.svc.Activate(ctx, m2.ID, capID, nil)
	if err != nil {
		t.Fatalf("activate m2: %v", err)
	}
	if binding.ModelVersionID != m2.ID {
		t.Fatalf("binding points at %s, want %s", binding.ModelVersionID, m2.ID)
	}
	if fx.repo.items[m1.ID].Stage != StageArchived {
		t.Fatalf("previous active model should be archived, got %s", fx.repo.items[m1.ID].Stage)
	}
	promos, _ := fx.svc.Promotions(ctx, m1.ID)
	found := false
	for _, p := range promos {
		if p.Action == ActionArchive {
			found = true
		}
	}
	if !found {
		t.Fatalf("archive promotion not recorded for m1: %+v", promos)
	}
}

func TestRollbackRestoresPriorVersion(t *testing.T) {
	fx := newRegistryFixture()
	ctx := context.Background()
	capID := fx.newCapability(ai_capability.AcceptanceCriteria{})
	m1 := fx.newModel(t, StageProduction)
	m2 := fx.newModel(t, StageProduction)

	if _, err := fx.svc.Activate(ctx, m1.ID, capID, nil); err != nil {
		t.Fatalf("activate m1: %v", err)
	}
	if _, err := fx.svc.Activate(ctx, m2.ID, capID, nil); err != nil {
		t.Fatalf("activate m2: %v", err)
	}

	binding, err := fx.svc.Rollback(ctx, m2.ID, capID, nil)
	if err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if binding.ModelVersionID != m1.ID {
		t.Fatalf("rollback binding points at %s, want %s", binding.ModelVersionID, m1.ID)
	}
	if fx.repo.items[m1.ID].Stage != StageProduction {
		t.Fatalf("rolled-back-to model should be production again, got %s", fx.repo.items[m1.ID].Stage)
	}
	promos, _ := fx.svc.Promotions(ctx, m1.ID)
	if len(promos) == 0 || promos[0].Action != ActionRollback {
		t.Fatalf("rollback promotion not recorded: %+v", promos)
	}
}

func TestRollbackValidation(t *testing.T) {
	fx := newRegistryFixture()
	ctx := context.Background()
	capID := fx.newCapability(ai_capability.AcceptanceCriteria{})
	m1 := fx.newModel(t, StageProduction)
	m2 := fx.newModel(t, StageProduction)

	// No active binding at all.
	if _, err := fx.svc.Rollback(ctx, m1.ID, capID, nil); err == nil {
		t.Fatalf("rollback without an active binding should fail")
	}
	if _, err := fx.svc.Activate(ctx, m1.ID, capID, nil); err != nil {
		t.Fatalf("activate: %v", err)
	}
	// m2 is not the active version.
	if _, err := fx.svc.Rollback(ctx, m2.ID, capID, nil); err == nil {
		t.Fatalf("rollback of a non-active model should fail")
	}
	// m1 is active but has no prior version.
	if _, err := fx.svc.Rollback(ctx, m1.ID, capID, nil); err == nil {
		t.Fatalf("rollback without a prior version should fail")
	}
}

func TestAcceptanceCheckEndpointLogic(t *testing.T) {
	fx := newRegistryFixture()
	ctx := context.Background()
	m := fx.newModel(t, StageCandidate)
	capID := fx.newCapability(ai_capability.AcceptanceCriteria{Rules: []ai_capability.AcceptanceRule{
		{Metric: "rmse", Operator: ai_capability.OpLTE, Threshold: 10},
	}})
	fx.reports.reports[m.ID] = map[string]any{"metrics": map[string]any{"rmse": 4.2}}

	check, err := fx.svc.AcceptanceCheck(ctx, m.ID, capID)
	if err != nil {
		t.Fatalf("AcceptanceCheck: %v", err)
	}
	if !check.Passed || len(check.Checks) != 1 || *check.Checks[0].Actual != 4.2 {
		t.Fatalf("unexpected check: %+v", check)
	}
}
