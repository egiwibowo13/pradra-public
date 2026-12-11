package ai_solution

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

type fakeRepo struct {
	sols      map[uuid.UUID]*Solution
	byName    map[string]uuid.UUID // key: workspaceID+":"+name
	createErr error
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{sols: map[uuid.UUID]*Solution{}, byName: map[string]uuid.UUID{}}
}

func wsKey(wsID uuid.UUID, name string) string { return wsID.String() + ":" + name }

func (f *fakeRepo) Create(ctx context.Context, in CreateInput) (*Solution, error) {
	if f.createErr != nil {
		return nil, f.createErr
	}
	if _, dup := f.byName[wsKey(in.WorkspaceID, in.Name)]; dup {
		return nil, domerr.New(domerr.CodeConflict, "solution name already exists in this workspace")
	}
	s := &Solution{
		ID: uuid.New(), WorkspaceID: in.WorkspaceID, Name: in.Name,
		Description: in.Description, BusinessDomain: in.BusinessDomain,
		Status: StatusDraft, Metadata: in.Metadata, OwnerID: in.OwnerID, Version: 1,
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if s.Metadata == nil {
		s.Metadata = map[string]any{}
	}
	f.sols[s.ID] = s
	f.byName[wsKey(in.WorkspaceID, in.Name)] = s.ID
	return s, nil
}

func (f *fakeRepo) CountByOrg(ctx context.Context, orgID uuid.UUID) (int, error) {
	// Tests wire no org resolver, so this is not exercised by the quota path.
	return len(f.sols), nil
}

func (f *fakeRepo) HasSample(ctx context.Context, workspaceID uuid.UUID) (bool, error) {
	for _, s := range f.sols {
		if s.DeletedAt == nil && s.WorkspaceID == workspaceID && s.IsSample {
			return true, nil
		}
	}
	return false, nil
}

func (f *fakeRepo) EnsureDefaultGenerative(ctx context.Context, workspaceID uuid.UUID, name string) (*Solution, error) {
	for _, s := range f.sols {
		if s.DeletedAt == nil && s.WorkspaceID == workspaceID && s.IsDefaultGenerative {
			cp := *s
			return &cp, nil
		}
	}
	s := &Solution{
		ID: uuid.New(), WorkspaceID: workspaceID, Name: name,
		Status: StatusActive, Metadata: map[string]any{}, IsDefaultGenerative: true, Version: 1,
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	f.sols[s.ID] = s
	return s, nil
}

func (f *fakeRepo) GetByID(ctx context.Context, id uuid.UUID) (*Solution, error) {
	s, ok := f.sols[id]
	if !ok || s.DeletedAt != nil {
		return nil, domerr.New(domerr.CodeNotFound, "solution not found")
	}
	cp := *s
	return &cp, nil
}

func (f *fakeRepo) List(ctx context.Context, p ListParams) ([]*Solution, int, error) {
	var all []*Solution
	for _, s := range f.sols {
		if s.DeletedAt != nil || s.WorkspaceID != p.WorkspaceID {
			continue
		}
		if p.Status != "" && s.Status != p.Status {
			continue
		}
		cp := *s
		all = append(all, &cp)
	}
	total := len(all)
	p.Normalize()
	start := p.Offset()
	if start > total {
		start = total
	}
	end := start + p.PageSize
	if end > total {
		end = total
	}
	return all[start:end], total, nil
}

func (f *fakeRepo) Update(ctx context.Context, id uuid.UUID, in UpdateInput) (*Solution, error) {
	s, ok := f.sols[id]
	if !ok || s.DeletedAt != nil {
		return nil, domerr.New(domerr.CodeNotFound, "solution not found")
	}
	if in.Name != nil {
		s.Name = *in.Name
	}
	if in.Description != nil {
		s.Description = *in.Description
	}
	if in.BusinessDomain != nil {
		s.BusinessDomain = *in.BusinessDomain
	}
	if in.Metadata != nil {
		s.Metadata = *in.Metadata
	}
	if in.OwnerID != nil {
		s.OwnerID = in.OwnerID
	}
	cp := *s
	return &cp, nil
}

func (f *fakeRepo) UpdateStatus(ctx context.Context, id uuid.UUID, status Status) (*Solution, error) {
	s, ok := f.sols[id]
	if !ok || s.DeletedAt != nil {
		return nil, domerr.New(domerr.CodeNotFound, "solution not found")
	}
	s.Status = status
	cp := *s
	return &cp, nil
}

func (f *fakeRepo) Delete(ctx context.Context, id uuid.UUID) error {
	s, ok := f.sols[id]
	if !ok || s.DeletedAt != nil {
		return domerr.New(domerr.CodeNotFound, "solution not found")
	}
	now := time.Now()
	s.DeletedAt = &now
	s.Status = StatusArchived
	return nil
}

func TestCreateValidation(t *testing.T) {
	ctx := context.Background()
	ws := uuid.New()
	svc := NewService(newFakeRepo())
	if _, err := svc.Create(ctx, CreateInput{WorkspaceID: ws, Name: ""}); err == nil {
		t.Fatal("expected error for empty name")
	}
	if _, err := svc.Create(ctx, CreateInput{Name: "X"}); err == nil {
		t.Fatal("expected error for missing workspace_id")
	}
}

func TestCreateAndLifecycle(t *testing.T) {
	ctx := context.Background()
	ws := uuid.New()
	svc := NewService(newFakeRepo())
	s, err := svc.Create(ctx, CreateInput{WorkspaceID: ws, Name: "Asset Intel", BusinessDomain: "manufacturing"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if s.Status != StatusDraft {
		t.Errorf("status = %q, want draft", s.Status)
	}

	// draft → active
	s, err = svc.Activate(ctx, s.ID)
	if err != nil || s.Status != StatusActive {
		t.Fatalf("activate: %v status=%q", err, s.Status)
	}
	// active → deprecated
	s, err = svc.Deprecate(ctx, s.ID)
	if err != nil || s.Status != StatusDeprecated {
		t.Fatalf("deprecate: %v status=%q", err, s.Status)
	}
	// deprecated → archived
	s, err = svc.Archive(ctx, s.ID)
	if err != nil || s.Status != StatusArchived {
		t.Fatalf("archive: %v status=%q", err, s.Status)
	}
	// archived → draft (revive)
	s, err = svc.Revive(ctx, s.ID)
	if err != nil || s.Status != StatusDraft {
		t.Fatalf("revive: %v status=%q", err, s.Status)
	}
}

func TestIllegalTransitions(t *testing.T) {
	ctx := context.Background()
	ws := uuid.New()
	svc := NewService(newFakeRepo())
	s, _ := svc.Create(ctx, CreateInput{WorkspaceID: ws, Name: "S"})
	// cannot deprecate a draft
	if _, err := svc.Deprecate(ctx, s.ID); err == nil {
		t.Fatal("expected error deprecating a draft")
	}
	// cannot archive a draft
	if _, err := svc.Archive(ctx, s.ID); err == nil {
		t.Fatal("expected error archiving a draft")
	}
}

func TestCreateNameConflictPerWorkspace(t *testing.T) {
	ctx := context.Background()
	ws := uuid.New()
	svc := NewService(newFakeRepo())
	if _, err := svc.Create(ctx, CreateInput{WorkspaceID: ws, Name: "Dup"}); err != nil {
		t.Fatal(err)
	}
	_, err := svc.Create(ctx, CreateInput{WorkspaceID: ws, Name: "Dup"})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("expected conflict, got %v", err)
	}
	// same name in a different workspace is allowed
	ws2 := uuid.New()
	if _, err := svc.Create(ctx, CreateInput{WorkspaceID: ws2, Name: "Dup"}); err != nil {
		t.Fatalf("cross-workspace same name should be allowed: %v", err)
	}
}

func TestListRequiresWorkspace(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	if _, _, err := svc.List(ctx, ListParams{Page: 1, PageSize: 10}); err == nil {
		t.Fatal("expected error when workspace_id missing")
	}
}
