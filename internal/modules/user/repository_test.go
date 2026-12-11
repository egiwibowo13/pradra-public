package user

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/aiforge/aiforge/internal/modules/organization"
	"github.com/aiforge/aiforge/internal/modules/rbac"
	"github.com/aiforge/aiforge/internal/modules/workspace"
	"github.com/aiforge/aiforge/internal/pkg/auth"
	"github.com/aiforge/aiforge/internal/pkg/db"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// realOrgProvisioner mirrors cmd/aiforge/main.go's orgSelfServeProvisioner
// (which lives in package main and so can't be imported here): it exercises
// the real organization + rbac + workspace transactional helpers so
// CreateWithOrg is tested against actual Postgres behavior, not a fake.
type realOrgProvisioner struct{}

func (realOrgProvisioner) ProvisionTx(ctx context.Context, tx pgx.Tx, userID uuid.UUID, name, slug string) (*organization.Organization, *workspace.Workspace, error) {
	org, err := organization.CreateActiveTx(ctx, tx, organization.CreateInput{Name: name, Slug: slug, Config: map[string]any{}})
	if err != nil {
		return nil, nil, err
	}
	if err := rbac.AssignOrgAdminTx(ctx, tx, userID, org.ID); err != nil {
		return nil, nil, err
	}
	ws, err := workspace.CreateTx(ctx, tx, workspace.CreateWorkspaceInput{
		OrganizationID: org.ID, Name: "Default", Slug: "default", Config: map[string]any{},
	})
	if err != nil {
		return nil, nil, err
	}
	return org, ws, nil
}

func testDSN() string {
	if v := os.Getenv("AIFORGE_DB_DSN"); v != "" {
		return v
	}
	return os.Getenv("TEST_DB_DSN")
}

func skipIfNoDB(t *testing.T) (*db.Pool, context.Context) {
	t.Helper()
	d := testDSN()
	if d == "" {
		t.Skip("AIFORGE_DB_DSN not set; skipping user integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	pool, err := db.New(ctx, d)
	if err != nil {
		t.Fatalf("db.New: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool, ctx
}

func uniqueEmail() string {
	return "u-it-" + uuid.NewString()[:8] + "@example.com"
}

func cleanupUser(ctx context.Context, pool *db.Pool, id uuid.UUID) {
	if id == (uuid.UUID{}) {
		return
	}
	_, _ = pool.Exec(ctx, "DELETE FROM refresh_tokens WHERE user_id = $1", id)
	_, _ = pool.Exec(ctx, "DELETE FROM users WHERE id = $1", id)
}

func TestRepoCreateGetByEmail(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	hash, _ := auth.HashPassword("password1")
	email := uniqueEmail()

	u, err := r.Create(ctx, CreateUserInput{
		Email: email, DisplayName: "U", PasswordHash: hash, Type: TypeStandard,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { cleanupUser(ctx, pool, u.ID) })

	got, err := r.GetByEmail(ctx, email)
	if err != nil {
		t.Fatalf("GetByEmail: %v", err)
	}
	if got.ID != u.ID {
		t.Errorf("id mismatch")
	}
	if got.PasswordHash != hash {
		t.Errorf("password hash not persisted")
	}
}

func TestRepoCreateEmailConflict(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	hash, _ := auth.HashPassword("password1")
	email := uniqueEmail()

	u, err := r.Create(ctx, CreateUserInput{Email: email, PasswordHash: hash, Type: TypeStandard})
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	t.Cleanup(func() { cleanupUser(ctx, pool, u.ID) })

	_, err = r.Create(ctx, CreateUserInput{Email: email, PasswordHash: hash, Type: TypeStandard})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("expected conflict, got %v", err)
	}
}

func TestRepoGetByIDNotFound(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	_, err := r.GetByID(ctx, uuid.New())
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("expected not-found, got %v", err)
	}
}

// TestRepoCreateWithOrgCommitsAtomically verifies self-serve registration
// (P-109) commits the user, the organization (active, not provisioned), and
// the org_admin role assignment together in one transaction.
func TestRepoCreateWithOrgCommitsAtomically(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	hash, _ := auth.HashPassword("password1")
	email := uniqueEmail()
	slug := "it-org-" + uuid.NewString()[:8]

	u, org, ws, err := r.CreateWithOrg(ctx, CreateUserInput{
		Email: email, DisplayName: "U", PasswordHash: hash, Type: TypeStandard,
	}, "IT Org "+slug, slug, realOrgProvisioner{})
	if err != nil {
		t.Fatalf("CreateWithOrg: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, "DELETE FROM user_roles WHERE user_id = $1", u.ID)
		cleanupUser(ctx, pool, u.ID)
		_, _ = pool.Exec(ctx, "DELETE FROM workspaces WHERE id = $1", ws.ID)
		_, _ = pool.Exec(ctx, "DELETE FROM organizations WHERE id = $1", org.ID)
	})

	if org.Status != organization.StatusActive {
		t.Errorf("organization status = %q, want active", org.Status)
	}
	if ws.OrganizationID != org.ID {
		t.Errorf("workspace organization_id = %v, want %v", ws.OrganizationID, org.ID)
	}
	if ws.Status != workspace.StatusActive {
		t.Errorf("workspace status = %q, want active", ws.Status)
	}

	var roleName string
	err = pool.QueryRow(ctx, `
SELECT r.name FROM user_roles ur
JOIN roles r ON r.id = ur.role_id
WHERE ur.user_id = $1 AND ur.scope_type = 'organization' AND ur.scope_id = $2`,
		u.ID, org.ID).Scan(&roleName)
	if err != nil {
		t.Fatalf("expected org_admin role assigned: %v", err)
	}
	if roleName != "org_admin" {
		t.Errorf("role = %q, want org_admin", roleName)
	}
}

// TestRepoCreateWithOrgRollsBackOnSlugConflict verifies that a slug conflict
// during organization creation rolls back the whole transaction: the user row
// must not survive a failed registration attempt.
func TestRepoCreateWithOrgRollsBackOnSlugConflict(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	hash, _ := auth.HashPassword("password1")
	slug := "it-dup-" + uuid.NewString()[:8]

	var existingOrgID uuid.UUID
	if err := pool.QueryRow(ctx,
		`INSERT INTO organizations (name, slug, status) VALUES ($1, $2, 'active') RETURNING id`,
		"Existing Org", slug).Scan(&existingOrgID); err != nil {
		t.Fatalf("seed organization: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM organizations WHERE id = $1", existingOrgID) })

	email := uniqueEmail()
	_, _, _, err := r.CreateWithOrg(ctx, CreateUserInput{
		Email: email, DisplayName: "U", PasswordHash: hash, Type: TypeStandard,
	}, "New Org", slug, realOrgProvisioner{})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("expected conflict, got %v", err)
	}
	if _, err := r.GetByEmail(ctx, email); err == nil {
		t.Fatal("expected user row to be rolled back on org slug conflict")
	}
}

func TestRepoRefreshTokenRotation(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	hash, _ := auth.HashPassword("password1")
	email := uniqueEmail()
	u, err := r.Create(ctx, CreateUserInput{Email: email, PasswordHash: hash, Type: TypeStandard})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { cleanupUser(ctx, pool, u.ID) })

	fam := uuid.New()
	jti1 := auth.NewJTI()
	if err := r.StoreRefreshToken(ctx, StoreRefreshInput{
		UserID: u.ID, JTI: jti1, FamilyID: fam,
		ExpiresAt: time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatalf("Store: %v", err)
	}

	rt, err := r.GetRefreshToken(ctx, jti1)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if rt.Status != RefreshActive {
		t.Errorf("status = %q, want active", rt.Status)
	}

	// Rotate: revoke old, store new in same family.
	if err := r.RevokeRefreshToken(ctx, jti1); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	jti2 := auth.NewJTI()
	if err := r.StoreRefreshToken(ctx, StoreRefreshInput{
		UserID: u.ID, JTI: jti2, FamilyID: fam,
		ExpiresAt: time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatalf("Store2: %v", err)
	}

	// Reusing rotated jti → family revoked.
	if err := r.RevokeRefreshFamily(ctx, fam); err != nil {
		t.Fatalf("RevokeFamily: %v", err)
	}
	rt2, _ := r.GetRefreshToken(ctx, jti2)
	if rt2.Status != RefreshRevoked {
		t.Errorf("jti2 should be revoked with family, got %q", rt2.Status)
	}
}

func TestRepoResetPasswordConsumesTokenAndRevokesRefresh(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	hash, _ := auth.HashPassword("password1")
	email := uniqueEmail()
	u, err := r.Create(ctx, CreateUserInput{Email: email, PasswordHash: hash, Type: TypeStandard})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, "DELETE FROM password_reset_tokens WHERE user_id = $1", u.ID)
		cleanupUser(ctx, pool, u.ID)
	})

	// A live refresh token must be revoked by a successful reset.
	if err := r.StoreRefreshToken(ctx, StoreRefreshInput{
		UserID: u.ID, JTI: auth.NewJTI(), FamilyID: uuid.New(), ExpiresAt: time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatalf("StoreRefreshToken: %v", err)
	}

	tok, err := r.CreatePasswordResetToken(ctx, CreatePasswordResetTokenInput{
		UserID: u.ID, TokenHash: "it-hash-" + uuid.NewString(), ExpiresAt: time.Now().Add(30 * time.Minute),
	})
	if err != nil {
		t.Fatalf("CreatePasswordResetToken: %v", err)
	}

	newHash, _ := auth.HashPassword("newpassword1")
	gotID, err := r.ResetPassword(ctx, tok.TokenHash, newHash)
	if err != nil {
		t.Fatalf("ResetPassword: %v", err)
	}
	if gotID != u.ID {
		t.Errorf("returned user id = %v, want %v", gotID, u.ID)
	}

	got, err := r.GetByID(ctx, u.ID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if got.PasswordHash != newHash {
		t.Error("password hash was not updated")
	}

	var active int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM refresh_tokens WHERE user_id = $1 AND status = 'active'`, u.ID,
	).Scan(&active); err != nil {
		t.Fatalf("count refresh: %v", err)
	}
	if active != 0 {
		t.Errorf("expected all refresh tokens revoked, %d still active", active)
	}

	// Token is single-use: consuming it again fails.
	if _, err := r.ResetPassword(ctx, tok.TokenHash, newHash); err == nil {
		t.Fatal("reusing a consumed reset token should fail")
	}
}

func TestRepoResetPasswordRejectsUnknownToken(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	newHash, _ := auth.HashPassword("newpassword1")
	_, err := r.ResetPassword(ctx, "no-such-hash-"+uuid.NewString(), newHash)
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeUnauthorized {
		t.Fatalf("expected unauthorized for unknown token, got %v", err)
	}
}

func TestRepoListSetStatusCount(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	r := NewRepository(pool)
	hash, _ := auth.HashPassword("password1")

	// Two users; one will be suspended so status filters/counts have signal.
	a, err := r.Create(ctx, CreateUserInput{Email: uniqueEmail(), DisplayName: "Alpha", PasswordHash: hash, Type: TypeStandard})
	if err != nil {
		t.Fatalf("create a: %v", err)
	}
	t.Cleanup(func() { cleanupUser(ctx, pool, a.ID) })
	b, err := r.Create(ctx, CreateUserInput{Email: uniqueEmail(), DisplayName: "Bravo", PasswordHash: hash, Type: TypeStandard})
	if err != nil {
		t.Fatalf("create b: %v", err)
	}
	t.Cleanup(func() { cleanupUser(ctx, pool, b.ID) })

	// Seed an active refresh token for a, then suspend and revoke.
	if err := r.StoreRefreshToken(ctx, StoreRefreshInput{
		UserID: a.ID, JTI: "it-" + uuid.NewString(), FamilyID: uuid.New(),
		ExpiresAt: time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatalf("store refresh: %v", err)
	}
	if _, err := r.SetStatus(ctx, a.ID, StatusSuspended); err != nil {
		t.Fatalf("set status: %v", err)
	}
	if err := r.RevokeActiveRefreshTokens(ctx, a.ID); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	var activeTokens int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM refresh_tokens WHERE user_id = $1 AND status = 'active'`, a.ID).
		Scan(&activeTokens); err != nil {
		t.Fatalf("count tokens: %v", err)
	}
	if activeTokens != 0 {
		t.Fatalf("expected 0 active tokens after revoke, got %d", activeTokens)
	}

	// Status filter returns the suspended user (a) — scoped by querying its id.
	got, total, err := r.List(ctx, ListParams{Status: StatusSuspended, Query: "Alpha"})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if total < 1 {
		t.Fatalf("expected >=1 suspended Alpha, got %d", total)
	}
	found := false
	for _, u := range got {
		if u.ID == a.ID {
			found = true
			if u.Status != StatusSuspended {
				t.Fatalf("status = %s, want suspended", u.Status)
			}
		}
	}
	if !found {
		t.Fatal("suspended user not in filtered list")
	}

	// CountByStatus reflects both statuses existing.
	counts, err := r.CountByStatus(ctx)
	if err != nil {
		t.Fatalf("count by status: %v", err)
	}
	if counts[StatusSuspended] < 1 || counts[StatusActive] < 1 {
		t.Fatalf("unexpected counts: %+v", counts)
	}
}
