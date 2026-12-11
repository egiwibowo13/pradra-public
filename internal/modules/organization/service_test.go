package organization

import (
	"context"
	"testing"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// fakeRepo is an in-memory Repository for unit-testing the service layer
// without a database. It implements just enough to exercise the business rules.
type fakeRepo struct {
	orgs    map[uuid.UUID]*Organization
	bySlug  map[string]uuid.UUID
	create  func(in CreateInput) (*Organization, error)
	getErr  error
	listErr error
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{orgs: map[uuid.UUID]*Organization{}, bySlug: map[string]uuid.UUID{}}
}

func (f *fakeRepo) Create(ctx context.Context, in CreateInput) (*Organization, error) {
	if f.create != nil {
		return f.create(in)
	}
	if _, dup := f.bySlug[in.Slug]; dup {
		return nil, domerr.New(domerr.CodeConflict, "slug already exists")
	}
	o := &Organization{
		ID:     uuid.New(),
		Name:   in.Name,
		Slug:   in.Slug,
		Status: StatusProvisioned,
		Config: in.Config,
	}
	if o.Config == nil {
		o.Config = map[string]any{}
	}
	f.orgs[o.ID] = o
	f.bySlug[o.Slug] = o.ID
	return o, nil
}

func (f *fakeRepo) GetByID(ctx context.Context, id uuid.UUID) (*Organization, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	o, ok := f.orgs[id]
	if !ok || o.Status == StatusDeleted {
		return nil, domerr.New(domerr.CodeNotFound, "organization not found")
	}
	cp := *o
	return &cp, nil
}

func (f *fakeRepo) List(ctx context.Context, p ListParams) ([]*Organization, int, error) {
	if f.listErr != nil {
		return nil, 0, f.listErr
	}
	var all []*Organization
	for _, o := range f.orgs {
		if o.Status == StatusDeleted {
			continue
		}
		if p.Status != "" && o.Status != p.Status {
			continue
		}
		cp := *o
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

func (f *fakeRepo) ListByIDs(ctx context.Context, ids []uuid.UUID, p ListParams) ([]*Organization, int, error) {
	if f.listErr != nil {
		return nil, 0, f.listErr
	}
	want := map[uuid.UUID]bool{}
	for _, id := range ids {
		want[id] = true
	}
	var all []*Organization
	for _, o := range f.orgs {
		if o.Status == StatusDeleted || !want[o.ID] {
			continue
		}
		if p.Status != "" && o.Status != p.Status {
			continue
		}
		cp := *o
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

func (f *fakeRepo) Update(ctx context.Context, id uuid.UUID, in UpdateInput) (*Organization, error) {
	o, ok := f.orgs[id]
	if !ok || o.Status == StatusDeleted {
		return nil, domerr.New(domerr.CodeNotFound, "organization not found")
	}
	if in.Name != nil {
		o.Name = *in.Name
	}
	if in.Config != nil {
		o.Config = *in.Config
	}
	cp := *o
	return &cp, nil
}

func (f *fakeRepo) UpdateStatus(ctx context.Context, id uuid.UUID, status Status) (*Organization, error) {
	o, ok := f.orgs[id]
	if !ok || o.Status == StatusDeleted {
		return nil, domerr.New(domerr.CodeNotFound, "organization not found")
	}
	o.Status = status
	cp := *o
	return &cp, nil
}

func (f *fakeRepo) Delete(ctx context.Context, id uuid.UUID) error {
	o, ok := f.orgs[id]
	if !ok || o.Status == StatusDeleted {
		return domerr.New(domerr.CodeNotFound, "organization not found")
	}
	o.Status = StatusDeleted
	return nil
}

func (f *fakeRepo) CountByStatus(ctx context.Context) (map[Status]int, error) {
	out := map[Status]int{}
	for _, o := range f.orgs {
		if o.Status == StatusDeleted {
			continue
		}
		out[o.Status]++
	}
	return out, nil
}

func TestCreateValidation(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())

	cases := []struct {
		name string
		in   CreateInput
		code domerr.Code
	}{
		{"empty name", CreateInput{Name: "", Slug: "acme"}, domerr.CodeInvalidInput},
		{"whitespace name", CreateInput{Name: "   ", Slug: "acme"}, domerr.CodeInvalidInput},
		{"bad slug uppercase", CreateInput{Name: "Acme", Slug: "Acme"}, domerr.CodeInvalidInput},
		{"bad slug short", CreateInput{Name: "Acme", Slug: "ab"}, domerr.CodeInvalidInput},
		{"bad slug double hyphen", CreateInput{Name: "Acme", Slug: "ac--me"}, domerr.CodeInvalidInput},
		{"bad slug trailing hyphen", CreateInput{Name: "Acme", Slug: "acme-"}, domerr.CodeInvalidInput},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := svc.Create(ctx, c.in)
			de := domerr.As(err)
			if de == nil {
				t.Fatalf("expected domain error, got %v", err)
			}
			if de.Code != c.code {
				t.Errorf("code = %q, want %q", de.Code, c.code)
			}
		})
	}
}

func TestCreateSuccessDefaultsConfig(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	o, err := svc.Create(ctx, CreateInput{Name: "Acme", Slug: "acme"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if o.Status != StatusProvisioned {
		t.Errorf("status = %q, want provisioned", o.Status)
	}
	if o.Config == nil || len(o.Config) != 0 {
		t.Errorf("config = %v, want empty non-nil map", o.Config)
	}
}

func TestCreateSlugConflict(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	if _, err := svc.Create(ctx, CreateInput{Name: "Acme", Slug: "acme"}); err != nil {
		t.Fatalf("first Create: %v", err)
	}
	_, err := svc.Create(ctx, CreateInput{Name: "Acme Two", Slug: "acme"})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("expected conflict, got %v", err)
	}
}

func TestLifecycleTransitions(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	o, err := svc.Create(ctx, CreateInput{Name: "Acme", Slug: "acme"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	// provisioned -> active
	o, err = svc.Activate(ctx, o.ID)
	if err != nil || o.Status != StatusActive {
		t.Fatalf("activate: %v status=%q", err, o.Status)
	}
	// active -> suspended
	o, err = svc.Suspend(ctx, o.ID)
	if err != nil || o.Status != StatusSuspended {
		t.Fatalf("suspend: %v status=%q", err, o.Status)
	}
	// suspended -> active (reactivate)
	o, err = svc.Reactivate(ctx, o.ID)
	if err != nil || o.Status != StatusActive {
		t.Fatalf("reactivate: %v status=%q", err, o.Status)
	}
	// active -> deleted
	if err := svc.Delete(ctx, o.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	// deleted is terminal: get returns not-found
	_, err = svc.Get(ctx, o.ID)
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("expected not-found after delete, got %v", err)
	}
}

func TestIllegalTransitionsRejected(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	o, err := svc.Create(ctx, CreateInput{Name: "Acme", Slug: "acme"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	// provisioned cannot be suspended directly.
	if _, err := svc.Suspend(ctx, o.ID); err == nil {
		t.Fatal("expected error suspending a provisioned org")
	}
	// provisioned cannot be reactivated (not suspended).
	if _, err := svc.Reactivate(ctx, o.ID); err == nil {
		t.Fatal("expected error reactivating a provisioned org")
	}

	// active -> active is a no-op that should be rejected by the state machine.
	if _, err := svc.Activate(ctx, o.ID); err != nil {
		t.Fatalf("activate provisioned: %v", err)
	}
	if _, err := svc.Activate(ctx, o.ID); err == nil {
		t.Fatal("expected error activating an already-active org")
	}
}

func TestUpdateValidation(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	o, err := svc.Create(ctx, CreateInput{Name: "Acme", Slug: "acme"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	empty := ""
	if _, err := svc.Update(ctx, o.ID, UpdateInput{Name: &empty}); err == nil {
		t.Fatal("expected error for empty name update")
	}
}

func TestUpdateNotFound(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	_, err := svc.Update(ctx, uuid.New(), UpdateInput{})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("expected not-found, got %v", err)
	}
}

func TestListInvalidStatusFilter(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	if _, _, err := svc.List(ctx, ListParams{Status: "bogus"}); err == nil {
		t.Fatal("expected error for invalid status filter")
	}
}

// fakeAccessResolver is an in-memory OrgAccessResolver for unit-testing
// ListMine without RBAC or a database.
type fakeAccessResolver struct {
	ids             []uuid.UUID
	isPlatformAdmin bool
	err             error
}

func (f *fakeAccessResolver) MyOrganizationIDs(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, bool, error) {
	return f.ids, f.isPlatformAdmin, f.err
}

func TestListMineWithoutResolverFailsClearly(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	_, _, err := svc.ListMine(ctx, uuid.New(), ListParams{})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeInternal {
		t.Fatalf("expected internal error when resolver unset, got %v", err)
	}
}

func TestListMinePlatformAdminSeesEverything(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo()
	svc := NewService(repo)
	svc.SetAccessResolver(&fakeAccessResolver{isPlatformAdmin: true})
	if _, err := svc.Create(ctx, CreateInput{Name: "Acme", Slug: "acme"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, CreateInput{Name: "Globex", Slug: "globex"}); err != nil {
		t.Fatal(err)
	}

	orgs, total, err := svc.ListMine(ctx, uuid.New(), ListParams{})
	if err != nil {
		t.Fatalf("ListMine: %v", err)
	}
	if total != 2 || len(orgs) != 2 {
		t.Fatalf("expected 2 orgs for platform_admin, got total=%d len=%d", total, len(orgs))
	}
}

// TestListMineStandardUserSeesOnlyOwnOrg is the exact case motivating this
// endpoint: a standard org_admin (organization-scoped role, self-serve
// registration P-109) must see only their own org, not every organization,
// and must not need the platform-wide read:organization permission.
func TestListMineStandardUserSeesOnlyOwnOrg(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo()
	svc := NewService(repo)
	mine, err := svc.Create(ctx, CreateInput{Name: "Mine Inc", Slug: "mine-inc"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, CreateInput{Name: "Someone Else", Slug: "someone-else"}); err != nil {
		t.Fatal(err)
	}
	svc.SetAccessResolver(&fakeAccessResolver{ids: []uuid.UUID{mine.ID}})

	orgs, total, err := svc.ListMine(ctx, uuid.New(), ListParams{})
	if err != nil {
		t.Fatalf("ListMine: %v", err)
	}
	if total != 1 || len(orgs) != 1 || orgs[0].ID != mine.ID {
		t.Fatalf("expected only %v, got total=%d orgs=%+v", mine.ID, total, orgs)
	}
}

func TestListMineNoRolesSeesNothing(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo()
	svc := NewService(repo)
	if _, err := svc.Create(ctx, CreateInput{Name: "Acme", Slug: "acme"}); err != nil {
		t.Fatal(err)
	}
	svc.SetAccessResolver(&fakeAccessResolver{})

	orgs, total, err := svc.ListMine(ctx, uuid.New(), ListParams{})
	if err != nil {
		t.Fatalf("ListMine: %v", err)
	}
	if total != 0 || len(orgs) != 0 {
		t.Fatalf("expected no orgs for a user with no roles, got total=%d orgs=%+v", total, orgs)
	}
}
