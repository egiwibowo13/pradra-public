package user

import (
	"testing"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

func TestIntegrationIdentityUniqueAndAtomicSignup(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	repo := NewRepository(pool)

	// Sign up a user + identity + org atomically.
	email := uniqueEmail()
	slug := "it-" + uuid.NewString()[:8]
	u, org, _, err := repo.CreateUserWithIdentityAndOrg(ctx, CreateUserInput{
		Email: email, Type: TypeStandard, PasswordHash: "",
	}, IdentityInput{Provider: ProviderGoogle, Subject: "sub-" + uuid.NewString(), Email: email},
		"IT Org", slug, realOrgProvisioner{})
	if err != nil {
		t.Fatalf("CreateUserWithIdentityAndOrg: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, "DELETE FROM user_identities WHERE user_id = $1", u.ID)
		cleanupUser(ctx, pool, u.ID)
		_, _ = pool.Exec(ctx, "DELETE FROM workspaces WHERE organization_id = $1", org.ID)
		_, _ = pool.Exec(ctx, "DELETE FROM user_roles WHERE scope_id = $1", org.ID)
		_, _ = pool.Exec(ctx, "DELETE FROM organizations WHERE id = $1", org.ID)
	})

	// GetIdentity round-trips.
	ids0, err := repo.ListIdentitiesByUser(ctx, u.ID)
	if err != nil || len(ids0) == 0 {
		t.Fatalf("ListIdentitiesByUser: %v", err)
	}
	id, err := repo.GetIdentity(ctx, ProviderGoogle, ids0[0].ProviderSubject)
	if err != nil || id.UserID != u.ID {
		t.Fatalf("GetIdentity: %v (%+v)", err, id)
	}

	// A second link with the same (provider, subject) conflicts.
	_, err = repo.CreateIdentity(ctx, u.ID, ProviderGoogle, id.ProviderSubject, email)
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("expected conflict on duplicate identity, got %v", err)
	}

	// Atomicity: a sign-up that fails provisioning (reused org slug) leaves no
	// orphan user/identity.
	email2 := uniqueEmail()
	_, _, _, err = repo.CreateUserWithIdentityAndOrg(ctx, CreateUserInput{
		Email: email2, Type: TypeStandard,
	}, IdentityInput{Provider: ProviderGoogle, Subject: "sub-" + uuid.NewString(), Email: email2},
		"IT Org 2", slug /* dup slug → provision fails */, realOrgProvisioner{})
	if err == nil {
		t.Fatal("expected provisioning failure on duplicate slug")
	}
	if _, err := repo.GetByEmail(ctx, email2); domerr.As(err) == nil || domerr.As(err).Code != domerr.CodeNotFound {
		t.Fatalf("orphan user must not exist after rollback, got %v", err)
	}
}

func TestIntegrationConsumeLoginState(t *testing.T) {
	pool, ctx := skipIfNoDB(t)
	repo := NewRepository(pool)

	state := "st-" + uuid.NewString()
	if err := repo.CreateLoginState(ctx, LoginState{
		State: state, Provider: "google", Nonce: "n", Verifier: "v",
		ExpiresAt: time.Now().Add(time.Minute),
	}); err != nil {
		t.Fatalf("CreateLoginState: %v", err)
	}
	got, err := repo.ConsumeLoginState(ctx, state)
	if err != nil || got.Nonce != "n" || got.Verifier != "v" {
		t.Fatalf("ConsumeLoginState: %v (%+v)", err, got)
	}
	// Single-use: a second consume finds nothing.
	if _, err := repo.ConsumeLoginState(ctx, state); domerr.As(err) == nil {
		t.Fatalf("expected state consumed, got %v", err)
	}
}
