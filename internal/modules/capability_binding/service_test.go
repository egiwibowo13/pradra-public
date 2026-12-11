package capability_binding

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// fakeRepo simulates the single-active constraint in memory.
type fakeRepo struct {
	bindings map[uuid.UUID][]*Binding // by capability
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{bindings: map[uuid.UUID][]*Binding{}}
}

func (f *fakeRepo) SetActive(ctx context.Context, in SetActiveInput) (*Binding, error) {
	// deactivate existing active
	for _, b := range f.bindings[in.CapabilityID] {
		if b.Active {
			b.Active = false
		}
	}
	// upsert
	for _, b := range f.bindings[in.CapabilityID] {
		if b.ModelVersionID == in.ModelVersionID {
			b.Active = true
			b.Note = in.Note
			b.Version++
			b.UpdatedAt = time.Now()
			cp := *b
			return &cp, nil
		}
	}
	b := &Binding{
		ID: uuid.New(), CapabilityID: in.CapabilityID, ModelVersionID: in.ModelVersionID,
		Active: true, Note: in.Note, Version: 1, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	f.bindings[in.CapabilityID] = append(f.bindings[in.CapabilityID], b)
	cp := *b
	return &cp, nil
}

func (f *fakeRepo) GetActive(ctx context.Context, capabilityID uuid.UUID) (*Binding, error) {
	for _, b := range f.bindings[capabilityID] {
		if b.Active {
			cp := *b
			return &cp, nil
		}
	}
	return nil, domerr.New(domerr.CodeNotFound, "no active binding for capability")
}

func (f *fakeRepo) ListByCapability(ctx context.Context, capabilityID uuid.UUID) ([]*Binding, error) {
	out := make([]*Binding, 0, len(f.bindings[capabilityID]))
	for _, b := range f.bindings[capabilityID] {
		cp := *b
		out = append(out, &cp)
	}
	return out, nil
}

func TestSetActiveOnlyOneActive(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	cap := uuid.New()
	m1, m2 := uuid.New(), uuid.New()

	b1, err := svc.SetActive(ctx, SetActiveInput{CapabilityID: cap, ModelVersionID: m1, Note: "v1"})
	if err != nil {
		t.Fatalf("SetActive m1: %v", err)
	}
	if !b1.Active || b1.ModelVersionID != m1 {
		t.Fatalf("unexpected binding: %+v", b1)
	}

	// set m2 active → m1 must deactivate
	b2, err := svc.SetActive(ctx, SetActiveInput{CapabilityID: cap, ModelVersionID: m2})
	if err != nil {
		t.Fatalf("SetActive m2: %v", err)
	}
	if !b2.Active || b2.ModelVersionID != m2 {
		t.Fatalf("unexpected binding: %+v", b2)
	}
	active, err := svc.GetActive(ctx, cap)
	if err != nil || active.ModelVersionID != m2 {
		t.Fatalf("active should be m2, got %+v err=%v", active, err)
	}

	// reactivate m1 → version bumped, m2 deactivated
	b1b, err := svc.SetActive(ctx, SetActiveInput{CapabilityID: cap, ModelVersionID: m1, Note: "v1-back"})
	if err != nil {
		t.Fatalf("SetActive m1 again: %v", err)
	}
	if b1b.Version != 2 {
		t.Errorf("reactivated binding version = %d, want 2", b1b.Version)
	}
	if b1b.Note != "v1-back" {
		t.Errorf("note = %q", b1b.Note)
	}
	active, _ = svc.GetActive(ctx, cap)
	if active.ModelVersionID != m1 {
		t.Errorf("active should be m1 again")
	}
}

func TestGetActiveNotFound(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	_, err := svc.GetActive(ctx, uuid.New())
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("expected not-found, got %v", err)
	}
}

func TestListHistory(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	cap := uuid.New()
	svc.SetActive(ctx, SetActiveInput{CapabilityID: cap, ModelVersionID: uuid.New()})
	svc.SetActive(ctx, SetActiveInput{CapabilityID: cap, ModelVersionID: uuid.New()})
	hist, err := svc.ListHistory(ctx, cap)
	if err != nil {
		t.Fatalf("ListHistory: %v", err)
	}
	if len(hist) != 2 {
		t.Errorf("history len = %d, want 2", len(hist))
	}
}

func TestSetActiveValidation(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	if _, err := svc.SetActive(ctx, SetActiveInput{ModelVersionID: uuid.New()}); err == nil {
		t.Fatal("expected error for missing capability_id")
	}
	if _, err := svc.SetActive(ctx, SetActiveInput{CapabilityID: uuid.New()}); err == nil {
		t.Fatal("expected error for missing model_version_id")
	}
}
