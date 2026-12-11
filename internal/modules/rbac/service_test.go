package rbac

import (
	"context"
	"testing"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

type fakeRepo struct {
	roles       map[string]*Role                // by name+scope
	permissions map[string]uuid.UUID            // by "action:resource"
	rolePerms   map[uuid.UUID]map[string]bool   // roleID -> set of "action:resource"
	assignments map[uuid.UUID][]AssignRoleInput // userID -> assignments
	assignErr   error
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{
		roles:       map[string]*Role{},
		permissions: map[string]uuid.UUID{},
		rolePerms:   map[uuid.UUID]map[string]bool{},
		assignments: map[uuid.UUID][]AssignRoleInput{},
	}
}

func (f *fakeRepo) key(name string, scope ScopeType) string { return name + "|" + string(scope) }

func (f *fakeRepo) ListRoles(ctx context.Context) ([]*Role, error) {
	var out []*Role
	for _, r := range f.roles {
		out = append(out, r)
	}
	return out, nil
}

func (f *fakeRepo) GetRoleByName(ctx context.Context, name string, scope ScopeType) (*Role, error) {
	r, ok := f.roles[f.key(name, scope)]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "role not found")
	}
	return r, nil
}

func (f *fakeRepo) AssignRole(ctx context.Context, in AssignRoleInput) error {
	if f.assignErr != nil {
		return f.assignErr
	}
	f.assignments[in.UserID] = append(f.assignments[in.UserID], in)
	return nil
}

func (f *fakeRepo) ListUserRoles(ctx context.Context, userID uuid.UUID) ([]*UserRole, error) {
	var out []*UserRole
	for _, a := range f.assignments[userID] {
		out = append(out, &UserRole{UserID: a.UserID, RoleID: a.RoleID, ScopeType: a.ScopeType, ScopeID: a.ScopeID})
	}
	return out, nil
}

func (f *fakeRepo) HasPermission(ctx context.Context, userID uuid.UUID, action, resource string, scopeIDs []uuid.UUID) (bool, error) {
	permKey := action + ":" + resource
	for _, a := range f.assignments[userID] {
		perms := f.rolePerms[a.RoleID]
		if !perms[permKey] {
			continue
		}
		if a.ScopeType == ScopePlatform {
			return true, nil
		}
		for _, sid := range scopeIDs {
			if a.ScopeID != nil && *a.ScopeID == sid {
				return true, nil
			}
		}
	}
	return false, nil
}

// seedRole adds a role with a set of permissions to the fake repo.
func seedRole(f *fakeRepo, name string, scope ScopeType, perms ...string) *Role {
	r := &Role{ID: uuid.New(), Name: name, Scope: scope}
	f.roles[f.key(name, scope)] = r
	set := map[string]bool{}
	for _, p := range perms {
		set[p] = true
	}
	f.rolePerms[r.ID] = set
	return r
}

func TestCheckPlatformScope(t *testing.T) {
	ctx := context.Background()
	f := newFakeRepo()
	seedRole(f, "platform_admin", ScopePlatform, "create:organization", "read:workspace")
	svc := NewService(f)
	uid := uuid.New()
	f.AssignRole(ctx, AssignRoleInput{UserID: uid, RoleID: f.roles["platform_admin|platform"].ID, ScopeType: ScopePlatform})

	ok, err := svc.Check(ctx, uid, "create", "organization", nil)
	if err != nil || !ok {
		t.Fatalf("platform admin should have create:organization, got ok=%v err=%v", ok, err)
	}
	// Platform scope applies regardless of scopeIDs.
	ok, _ = svc.Check(ctx, uid, "read", "workspace", []uuid.UUID{uuid.New()})
	if !ok {
		t.Error("platform scope should apply to any scope id")
	}
}

func TestCheckOrganizationScope(t *testing.T) {
	ctx := context.Background()
	f := newFakeRepo()
	seedRole(f, "org_admin", ScopeOrganization, "create:workspace")
	svc := NewService(f)
	uid := uuid.New()
	org := uuid.New()
	f.AssignRole(ctx, AssignRoleInput{UserID: uid, RoleID: f.roles["org_admin|organization"].ID, ScopeType: ScopeOrganization, ScopeID: &org})

	// Matching org scope → allowed.
	ok, _ := svc.Check(ctx, uid, "create", "workspace", []uuid.UUID{org})
	if !ok {
		t.Error("org_admin should be allowed within its org")
	}
	// Different org → denied.
	ok, _ = svc.Check(ctx, uid, "create", "workspace", []uuid.UUID{uuid.New()})
	if ok {
		t.Error("org_admin should be denied for a different org")
	}
}

func TestCheckViewerDeniedWrite(t *testing.T) {
	ctx := context.Background()
	f := newFakeRepo()
	seedRole(f, "viewer", ScopeWorkspace, "read:workspace")
	svc := NewService(f)
	uid := uuid.New()
	ws := uuid.New()
	f.AssignRole(ctx, AssignRoleInput{UserID: uid, RoleID: f.roles["viewer|workspace"].ID, ScopeType: ScopeWorkspace, ScopeID: &ws})

	ok, _ := svc.Check(ctx, uid, "read", "workspace", []uuid.UUID{ws})
	if !ok {
		t.Error("viewer should read workspace")
	}
	ok, _ = svc.Check(ctx, uid, "create", "workspace", []uuid.UUID{ws})
	if ok {
		t.Error("viewer should be denied write")
	}
}

func TestAssignRoleValidation(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	// platform scope with scope_id → invalid
	if err := svc.AssignRole(ctx, AssignRoleInput{UserID: uuid.New(), RoleID: uuid.New(), ScopeType: ScopePlatform, ScopeID: ptrUUID(uuid.New())}); err == nil {
		t.Fatal("expected error: platform scope must not have scope_id")
	}
	// organization scope without scope_id → invalid
	if err := svc.AssignRole(ctx, AssignRoleInput{UserID: uuid.New(), RoleID: uuid.New(), ScopeType: ScopeOrganization}); err == nil {
		t.Fatal("expected error: org scope requires scope_id")
	}
	// invalid scope type
	if err := svc.AssignRole(ctx, AssignRoleInput{UserID: uuid.New(), RoleID: uuid.New(), ScopeType: "bogus"}); err == nil {
		t.Fatal("expected error for invalid scope_type")
	}
}

func TestAssignPlatformAdmin(t *testing.T) {
	ctx := context.Background()
	f := newFakeRepo()
	seedRole(f, "platform_admin", ScopePlatform, "create:organization", "read:workspace")
	svc := NewService(f)
	uid := uuid.New()
	if err := svc.AssignPlatformAdmin(ctx, uid); err != nil {
		t.Fatalf("AssignPlatformAdmin: %v", err)
	}
	ok, _ := svc.Check(ctx, uid, "create", "organization", nil)
	if !ok {
		t.Error("bootstrapped platform_admin should have permissions")
	}
}

func ptrUUID(id uuid.UUID) *uuid.UUID { return &id }

func TestMyOrganizationIDsOrgScopedRole(t *testing.T) {
	ctx := context.Background()
	f := newFakeRepo()
	role := seedRole(f, "org_admin", ScopeOrganization, "read:organization")
	svc := NewService(f)
	uid, orgID := uuid.New(), uuid.New()
	if err := svc.AssignRole(ctx, AssignRoleInput{UserID: uid, RoleID: role.ID, ScopeType: ScopeOrganization, ScopeID: ptrUUID(orgID)}); err != nil {
		t.Fatal(err)
	}

	ids, isPlatformAdmin, err := svc.MyOrganizationIDs(ctx, uid)
	if err != nil {
		t.Fatalf("MyOrganizationIDs: %v", err)
	}
	if isPlatformAdmin {
		t.Fatal("org_admin should not be reported as platform_admin")
	}
	if len(ids) != 1 || ids[0] != orgID {
		t.Fatalf("expected [%v], got %v", orgID, ids)
	}
}

func TestMyOrganizationIDsPlatformAdmin(t *testing.T) {
	ctx := context.Background()
	f := newFakeRepo()
	role := seedRole(f, "platform_admin", ScopePlatform, "create:organization")
	svc := NewService(f)
	uid := uuid.New()
	if err := svc.AssignRole(ctx, AssignRoleInput{UserID: uid, RoleID: role.ID, ScopeType: ScopePlatform}); err != nil {
		t.Fatal(err)
	}

	ids, isPlatformAdmin, err := svc.MyOrganizationIDs(ctx, uid)
	if err != nil {
		t.Fatalf("MyOrganizationIDs: %v", err)
	}
	if !isPlatformAdmin {
		t.Fatal("expected isPlatformAdmin=true")
	}
	if len(ids) != 0 {
		t.Fatalf("expected no explicit ids for a platform_admin, got %v", ids)
	}
}

func TestMyOrganizationIDsNoRoles(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeRepo())
	ids, isPlatformAdmin, err := svc.MyOrganizationIDs(ctx, uuid.New())
	if err != nil {
		t.Fatalf("MyOrganizationIDs: %v", err)
	}
	if isPlatformAdmin || len(ids) != 0 {
		t.Fatalf("expected no access for a user with no roles, got ids=%v isPlatformAdmin=%v", ids, isPlatformAdmin)
	}
}
