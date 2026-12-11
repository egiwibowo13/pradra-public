package workspace

import (
	"context"
	"testing"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// fakeRepo is an in-memory Repository for unit-testing the service without a DB.
type fakeRepo struct {
	ws        map[uuid.UUID]*Workspace
	members   map[[2]uuid.UUID]*Member // key: (workspaceID, userID)
	createErr error
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{
		ws:      map[uuid.UUID]*Workspace{},
		members: map[[2]uuid.UUID]*Member{},
	}
}

func (f *fakeRepo) CountByOrg(ctx context.Context, orgID uuid.UUID) (int, error) {
	n := 0
	for _, w := range f.ws {
		if w.OrganizationID == orgID && w.Status != StatusDeleted {
			n++
		}
	}
	return n, nil
}

func (f *fakeRepo) CreateWorkspace(ctx context.Context, in CreateWorkspaceInput) (*Workspace, error) {
	if f.createErr != nil {
		return nil, f.createErr
	}
	for _, w := range f.ws {
		if w.OrganizationID == in.OrganizationID && w.Slug == in.Slug && w.Status != StatusDeleted {
			return nil, domerr.New(domerr.CodeConflict, "slug already exists in this organization")
		}
	}
	w := &Workspace{
		ID:             uuid.New(),
		OrganizationID: in.OrganizationID,
		Name:           in.Name,
		Slug:           in.Slug,
		Status:         StatusActive,
		Config:         in.Config,
	}
	if w.Config == nil {
		w.Config = map[string]any{}
	}
	f.ws[w.ID] = w
	return w, nil
}

func (f *fakeRepo) GetWorkspace(ctx context.Context, id uuid.UUID) (*Workspace, error) {
	w, ok := f.ws[id]
	if !ok || w.Status == StatusDeleted {
		return nil, domerr.New(domerr.CodeNotFound, "workspace not found")
	}
	cp := *w
	return &cp, nil
}

func (f *fakeRepo) ListWorkspaces(ctx context.Context, p ListParams) ([]*Workspace, int, error) {
	var all []*Workspace
	for _, w := range f.ws {
		if w.Status == StatusDeleted || w.OrganizationID != p.OrganizationID {
			continue
		}
		if p.Status != "" && w.Status != p.Status {
			continue
		}
		cp := *w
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

func (f *fakeRepo) UpdateWorkspace(ctx context.Context, id uuid.UUID, in UpdateWorkspaceInput) (*Workspace, error) {
	w, ok := f.ws[id]
	if !ok || w.Status == StatusDeleted {
		return nil, domerr.New(domerr.CodeNotFound, "workspace not found")
	}
	if in.Name != nil {
		w.Name = *in.Name
	}
	if in.Config != nil {
		w.Config = *in.Config
	}
	cp := *w
	return &cp, nil
}

func (f *fakeRepo) UpdateWorkspaceStatus(ctx context.Context, id uuid.UUID, status Status) (*Workspace, error) {
	w, ok := f.ws[id]
	if !ok || w.Status == StatusDeleted {
		return nil, domerr.New(domerr.CodeNotFound, "workspace not found")
	}
	w.Status = status
	cp := *w
	return &cp, nil
}

func (f *fakeRepo) DeleteWorkspace(ctx context.Context, id uuid.UUID) error {
	w, ok := f.ws[id]
	if !ok || w.Status == StatusDeleted {
		return domerr.New(domerr.CodeNotFound, "workspace not found")
	}
	w.Status = StatusDeleted
	return nil
}

func (f *fakeRepo) AddMember(ctx context.Context, in AddMemberInput) (*Member, error) {
	key := [2]uuid.UUID{in.WorkspaceID, in.UserID}
	if _, dup := f.members[key]; dup {
		return nil, domerr.New(domerr.CodeConflict, "user is already a member of this workspace")
	}
	if _, ok := f.ws[in.WorkspaceID]; !ok {
		return nil, domerr.New(domerr.CodeNotFound, "workspace or user not found")
	}
	m := &Member{
		ID:          uuid.New(),
		WorkspaceID: in.WorkspaceID,
		UserID:      in.UserID,
		RoleID:      in.RoleID,
		Status:      MemberActive,
	}
	f.members[key] = m
	cp := *m
	return &cp, nil
}

func (f *fakeRepo) RemoveMember(ctx context.Context, workspaceID, userID uuid.UUID) error {
	key := [2]uuid.UUID{workspaceID, userID}
	if _, ok := f.members[key]; !ok {
		return domerr.New(domerr.CodeNotFound, "member not found")
	}
	delete(f.members, key)
	return nil
}

func (f *fakeRepo) ListMembers(ctx context.Context, workspaceID uuid.UUID) ([]*Member, error) {
	var out []*Member
	for _, m := range f.members {
		if m.WorkspaceID != workspaceID {
			continue
		}
		cp := *m
		out = append(out, &cp)
	}
	return out, nil
}

func (f *fakeRepo) GetMember(ctx context.Context, workspaceID, userID uuid.UUID) (*Member, error) {
	m, ok := f.members[[2]uuid.UUID{workspaceID, userID}]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "member not found")
	}
	cp := *m
	return &cp, nil
}

// --- tests ------------------------------------------------------------------

func TestCreateValidation(t *testing.T) {
	ctx := context.Background()
	org := uuid.New()
	svc := NewService(newFakeRepo())

	cases := []struct {
		name string
		in   CreateWorkspaceInput
	}{
		{"empty name", CreateWorkspaceInput{OrganizationID: org, Slug: "acme"}},
		{"missing org", CreateWorkspaceInput{Name: "Acme", Slug: "acme"}},
		{"bad slug", CreateWorkspaceInput{OrganizationID: org, Name: "Acme", Slug: "AC"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := svc.Create(ctx, c.in)
			de := domerr.As(err)
			if de == nil || de.Code != domerr.CodeInvalidInput {
				t.Fatalf("expected invalid_input, got %v", err)
			}
		})
	}
}

func TestCreateSuccess(t *testing.T) {
	ctx := context.Background()
	org := uuid.New()
	svc := NewService(newFakeRepo())
	w, err := svc.Create(ctx, CreateWorkspaceInput{
		OrganizationID: org, Name: "Asset Intel", Slug: "asset-intel",
		Config: map[string]any{"color": "blue"},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if w.Status != StatusActive {
		t.Errorf("status = %q, want active", w.Status)
	}
	if w.OrganizationID != org {
		t.Errorf("org id mismatch")
	}
}

func TestCreateSlugConflictPerOrg(t *testing.T) {
	ctx := context.Background()
	org := uuid.New()
	svc := NewService(newFakeRepo())
	if _, err := svc.Create(ctx, CreateWorkspaceInput{OrganizationID: org, Name: "A", Slug: "dup"}); err != nil {
		t.Fatalf("first: %v", err)
	}
	_, err := svc.Create(ctx, CreateWorkspaceInput{OrganizationID: org, Name: "B", Slug: "dup"})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("expected conflict, got %v", err)
	}
	// Same slug in a different org is allowed.
	org2 := uuid.New()
	if _, err := svc.Create(ctx, CreateWorkspaceInput{OrganizationID: org2, Name: "B", Slug: "dup"}); err != nil {
		t.Fatalf("cross-org same slug should be allowed: %v", err)
	}
}

func TestListRequiresOrg(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	if _, _, err := svc.List(ctx, ListParams{Page: 1, PageSize: 10}); err == nil {
		t.Fatal("expected error when organization_id missing")
	}
}

func TestListIsolationByOrg(t *testing.T) {
	ctx := context.Background()
	orgA, orgB := uuid.New(), uuid.New()
	svc := NewService(newFakeRepo())
	for _, s := range []string{"aaa", "aab"} {
		if _, err := svc.Create(ctx, CreateWorkspaceInput{OrganizationID: orgA, Name: s, Slug: s}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.Create(ctx, CreateWorkspaceInput{OrganizationID: orgB, Name: "bbb", Slug: "bbb"}); err != nil {
		t.Fatal(err)
	}
	wss, total, err := svc.List(ctx, ListParams{OrganizationID: orgA, Page: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if total != 2 || len(wss) != 2 {
		t.Errorf("orgA: total=%d len=%d, want 2/2", total, len(wss))
	}
}

func TestLifecycle(t *testing.T) {
	ctx := context.Background()
	org := uuid.New()
	svc := NewService(newFakeRepo())
	w, err := svc.Create(ctx, CreateWorkspaceInput{OrganizationID: org, Name: "A", Slug: "aaa"})
	if err != nil {
		t.Fatal(err)
	}
	// active -> archived
	w, err = svc.Archive(ctx, w.ID)
	if err != nil || w.Status != StatusArchived {
		t.Fatalf("archive: %v status=%q", err, w.Status)
	}
	// archived -> active (restore)
	w, err = svc.Restore(ctx, w.ID)
	if err != nil || w.Status != StatusActive {
		t.Fatalf("restore: %v status=%q", err, w.Status)
	}
	// illegal: archive an archived workspace (currently active now) -> archive again ok; restore active -> error
	if _, err := svc.Restore(ctx, w.ID); err == nil {
		t.Fatal("expected error restoring an active workspace")
	}
	// delete
	if err := svc.Delete(ctx, w.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := svc.Get(ctx, w.ID); err == nil {
		t.Fatal("expected not-found after delete")
	}
}

func TestMembership(t *testing.T) {
	ctx := context.Background()
	org := uuid.New()
	svc := NewService(newFakeRepo())
	w, err := svc.Create(ctx, CreateWorkspaceInput{OrganizationID: org, Name: "A", Slug: "aaa"})
	if err != nil {
		t.Fatal(err)
	}
	uid := uuid.New()

	m, err := svc.AddMember(ctx, AddMemberInput{WorkspaceID: w.ID, UserID: uid})
	if err != nil {
		t.Fatalf("AddMember: %v", err)
	}
	if m.Status != MemberActive {
		t.Errorf("member status = %q, want active", m.Status)
	}

	// duplicate -> conflict
	_, err = svc.AddMember(ctx, AddMemberInput{WorkspaceID: w.ID, UserID: uid})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("expected conflict on duplicate member, got %v", err)
	}

	// list
	members, err := svc.ListMembers(ctx, w.ID)
	if err != nil {
		t.Fatalf("ListMembers: %v", err)
	}
	if len(members) != 1 {
		t.Errorf("members = %d, want 1", len(members))
	}

	// remove
	if err := svc.RemoveMember(ctx, w.ID, uid); err != nil {
		t.Fatalf("RemoveMember: %v", err)
	}
	members, _ = svc.ListMembers(ctx, w.ID)
	if len(members) != 0 {
		t.Errorf("members after remove = %d, want 0", len(members))
	}
	// remove again -> not found
	if err := svc.RemoveMember(ctx, w.ID, uid); err == nil {
		t.Fatal("expected error removing absent member")
	}
}
