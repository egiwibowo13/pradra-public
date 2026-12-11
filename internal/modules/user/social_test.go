package user

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/auth"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
	"github.com/aiforge/aiforge/internal/pkg/oauth"
)

// fakeOIDC stands in for *oauth.GoogleClient, so the service is exercised with
// no HTTP and no real Google. It returns preset claims from the callback.
type fakeOIDC struct {
	exchangeErr error
	verifyErr   error
	claims      oauth.Claims
	seenNonce   string
}

func (f *fakeOIDC) AuthorizeURL(state, nonce, challenge string) string {
	return "https://accounts.google.com/o/oauth2/v2/auth?state=" + state + "&nonce=" + nonce
}

func (f *fakeOIDC) Exchange(ctx context.Context, code, verifier string) (string, error) {
	if f.exchangeErr != nil {
		return "", f.exchangeErr
	}
	return "id-token", nil
}

func (f *fakeOIDC) VerifyIDToken(ctx context.Context, raw, nonce string) (oauth.Claims, error) {
	f.seenNonce = nonce
	if f.verifyErr != nil {
		return oauth.Claims{}, f.verifyErr
	}
	return f.claims, nil
}

func newSocialService(t *testing.T, oidc OIDCClient) (*Service, *fakeRepo, *fakeOrgProvisioner) {
	t.Helper()
	tm := auth.New("test-secret", time.Minute, time.Hour)
	repo := newFakeRepo()
	svc := NewService(repo, tm)
	prov := newFakeOrgProvisioner()
	svc.SetOrgProvisioner(prov)
	if oidc != nil {
		svc.SetGoogleOIDC(oidc)
	}
	return svc, repo, prov
}

func verifiedClaims() oauth.Claims {
	return oauth.Claims{Sub: "google-sub-1", Email: "user@example.com", EmailVerified: true, Name: "Google User"}
}

// startAndComplete runs the full start→callback flow with a real state row.
func startAndComplete(t *testing.T, svc *Service) (*TokenPair, error) {
	t.Helper()
	start, err := svc.StartGoogle(context.Background())
	if err != nil {
		t.Fatalf("StartGoogle: %v", err)
	}
	return svc.CompleteGoogle(context.Background(), "auth-code", start.State)
}

func expectUnauthorized(t *testing.T, err error) {
	t.Helper()
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeUnauthorized {
		t.Fatalf("expected unauthorized, got %v", err)
	}
}

func TestGoogleDisabled(t *testing.T) {
	svc, _, _ := newSocialService(t, nil)
	if svc.GoogleEnabled() {
		t.Fatal("expected disabled")
	}
	if _, err := svc.StartGoogle(context.Background()); err == nil || domerr.As(err).Code != domerr.CodeNotFound {
		t.Fatalf("expected 404 when disabled, got %v", err)
	}
	if _, err := svc.CompleteGoogle(context.Background(), "c", "s"); err == nil || domerr.As(err).Code != domerr.CodeNotFound {
		t.Fatalf("expected 404 when disabled, got %v", err)
	}
}

func TestGoogleSignUpNewUser(t *testing.T) {
	oidc := &fakeOIDC{claims: verifiedClaims()}
	svc, repo, prov := newSocialService(t, oidc)

	pair, err := startAndComplete(t, svc)
	if err != nil {
		t.Fatalf("sign-up: %v", err)
	}
	if pair.AccessToken == "" || pair.RefreshToken == "" || pair.User == nil {
		t.Fatal("expected a full token pair")
	}
	if pair.User.PasswordHash != "" {
		t.Errorf("social user must have no password, got %q", pair.User.PasswordHash)
	}
	if len(prov.calls) != 1 {
		t.Fatalf("expected exactly one ProvisionTx call, got %d", len(prov.calls))
	}
	// Identity linked to the new user.
	ids, _ := repo.ListIdentitiesByUser(context.Background(), pair.User.ID)
	if len(ids) != 1 || ids[0].Provider != ProviderGoogle || ids[0].ProviderSubject != "google-sub-1" {
		t.Fatalf("expected one google identity, got %+v", ids)
	}
	// Org slug derived from display name.
	if prov.calls[0].slug != "google-user" {
		t.Errorf("slug = %q, want google-user", prov.calls[0].slug)
	}
}

func TestGoogleSignUpBootstrapsFirstUser(t *testing.T) {
	oidc := &fakeOIDC{claims: verifiedClaims()}
	svc, _, _ := newSocialService(t, oidc)
	assigner := &fakeAssigner{}
	svc.SetRoleAssigner(assigner)

	if _, err := startAndComplete(t, svc); err != nil {
		t.Fatalf("sign-up: %v", err)
	}
	if !assigner.called || len(assigner.userIDs) != 1 {
		t.Fatalf("first social user should be bootstrapped as platform_admin, got %+v", assigner)
	}
}

func TestGoogleLoginExistingIdentityUpdatesEmail(t *testing.T) {
	oidc := &fakeOIDC{claims: verifiedClaims()}
	svc, repo, prov := newSocialService(t, oidc)

	// Seed a user + identity with a stale email.
	u, _ := repo.Create(context.Background(), CreateUserInput{Email: "user@example.com", Type: TypeStandard})
	ident, _ := repo.CreateIdentity(context.Background(), u.ID, ProviderGoogle, "google-sub-1", "old@example.com")

	pair, err := startAndComplete(t, svc)
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	if pair.User.ID != u.ID {
		t.Fatalf("logged in as wrong user")
	}
	if len(prov.calls) != 0 {
		t.Fatalf("login must not provision a new org")
	}
	if repo.identities[ident.ID].Email != "user@example.com" {
		t.Errorf("identity email should refresh to the current verified email")
	}
}

func TestGoogleLinkExistingEmail(t *testing.T) {
	oidc := &fakeOIDC{claims: verifiedClaims()}
	svc, repo, prov := newSocialService(t, oidc)

	// Existing password user with the same verified email, no identity yet.
	hash, _ := auth.HashPassword("password1")
	u, _ := repo.Create(context.Background(), CreateUserInput{Email: "user@example.com", PasswordHash: hash, Type: TypeStandard})

	pair, err := startAndComplete(t, svc)
	if err != nil {
		t.Fatalf("link: %v", err)
	}
	if pair.User.ID != u.ID {
		t.Fatal("linked to wrong user")
	}
	if len(prov.calls) != 0 {
		t.Fatal("link must not create a new org")
	}
	if n, _ := repo.CountIdentitiesByUser(context.Background(), u.ID); n != 1 {
		t.Fatalf("expected identity linked, count=%d", n)
	}
	// Password login still works.
	if _, err := svc.Login(context.Background(), LoginInput{Email: "user@example.com", Password: "password1"}); err != nil {
		t.Fatalf("password login after link: %v", err)
	}
}

func TestGoogleEmailNotVerified(t *testing.T) {
	cl := verifiedClaims()
	cl.EmailVerified = false
	svc, _, _ := newSocialService(t, &fakeOIDC{claims: cl})
	_, err := startAndComplete(t, svc)
	expectUnauthorized(t, err)
}

func TestGoogleBadState(t *testing.T) {
	svc, _, _ := newSocialService(t, &fakeOIDC{claims: verifiedClaims()})
	_, err := svc.CompleteGoogle(context.Background(), "code", "never-issued")
	expectUnauthorized(t, err)
}

func TestGoogleStateSingleUse(t *testing.T) {
	svc, _, _ := newSocialService(t, &fakeOIDC{claims: verifiedClaims()})
	start, _ := svc.StartGoogle(context.Background())
	if _, err := svc.CompleteGoogle(context.Background(), "code", start.State); err != nil {
		t.Fatalf("first callback: %v", err)
	}
	_, err := svc.CompleteGoogle(context.Background(), "code", start.State)
	expectUnauthorized(t, err)
}

func TestGoogleStateExpired(t *testing.T) {
	svc, repo, _ := newSocialService(t, &fakeOIDC{claims: verifiedClaims()})
	start, _ := svc.StartGoogle(context.Background())
	repo.loginStates[start.State].ExpiresAt = time.Now().Add(-time.Minute)
	_, err := svc.CompleteGoogle(context.Background(), "code", start.State)
	expectUnauthorized(t, err)
}

func TestGoogleExchangeFailure(t *testing.T) {
	svc, _, _ := newSocialService(t, &fakeOIDC{claims: verifiedClaims(), exchangeErr: errors.New("boom")})
	_, err := startAndComplete(t, svc)
	expectUnauthorized(t, err)
}

func TestGoogleVerifyFailure(t *testing.T) {
	svc, _, _ := newSocialService(t, &fakeOIDC{verifyErr: errors.New("bad sig")})
	_, err := startAndComplete(t, svc)
	expectUnauthorized(t, err)
}

func TestGoogleLoginSuspendedUser(t *testing.T) {
	oidc := &fakeOIDC{claims: verifiedClaims()}
	svc, repo, _ := newSocialService(t, oidc)
	u, _ := repo.Create(context.Background(), CreateUserInput{Email: "user@example.com", Type: TypeStandard})
	repo.users[u.ID].Status = StatusSuspended
	_, _ = repo.CreateIdentity(context.Background(), u.ID, ProviderGoogle, "google-sub-1", "user@example.com")

	_, err := startAndComplete(t, svc)
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeUnauthorized || de.Message != "account is not active" {
		t.Fatalf("expected account-not-active 401, got %v", err)
	}
}

func TestGoogleLinkSuspendedUser(t *testing.T) {
	oidc := &fakeOIDC{claims: verifiedClaims()}
	svc, repo, _ := newSocialService(t, oidc)
	u, _ := repo.Create(context.Background(), CreateUserInput{Email: "user@example.com", Type: TypeStandard})
	repo.users[u.ID].Status = StatusSuspended // exists by email, no identity

	_, err := startAndComplete(t, svc)
	de := domerr.As(err)
	if de == nil || de.Message != "account is not active" {
		t.Fatalf("expected account-not-active, got %v", err)
	}
}

func TestGoogleSignUpSlugConflictRetries(t *testing.T) {
	oidc := &fakeOIDC{claims: verifiedClaims()}
	svc, _, prov := newSocialService(t, oidc)
	// Pre-take the plain slug so the first attempt collides and retries.
	prov.slugs["google-user"] = true

	pair, err := startAndComplete(t, svc)
	if err != nil {
		t.Fatalf("sign-up with slug conflict: %v", err)
	}
	if pair.User == nil {
		t.Fatal("expected user created on retry")
	}
	// Exactly one successful provision (the retried one).
	if len(prov.calls) != 1 {
		t.Fatalf("expected one successful provision, got %d", len(prov.calls))
	}
	if prov.calls[0].slug == "google-user" {
		t.Fatal("retry should use a suffixed slug")
	}
}

func TestUnlinkLastMethodBlocked(t *testing.T) {
	svc, repo, _ := newSocialService(t, &fakeOIDC{claims: verifiedClaims()})
	u, _ := repo.Create(context.Background(), CreateUserInput{Email: "user@example.com", Type: TypeStandard}) // no password
	_, _ = repo.CreateIdentity(context.Background(), u.ID, ProviderGoogle, "google-sub-1", "user@example.com")

	err := svc.UnlinkIdentity(context.Background(), u.ID, ProviderGoogle)
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("expected 409 on last-method unlink, got %v", err)
	}
}

func TestUnlinkWithPasswordSucceeds(t *testing.T) {
	svc, repo, _ := newSocialService(t, &fakeOIDC{claims: verifiedClaims()})
	hash, _ := auth.HashPassword("password1")
	u, _ := repo.Create(context.Background(), CreateUserInput{Email: "user@example.com", PasswordHash: hash, Type: TypeStandard})
	_, _ = repo.CreateIdentity(context.Background(), u.ID, ProviderGoogle, "google-sub-1", "user@example.com")

	if err := svc.UnlinkIdentity(context.Background(), u.ID, ProviderGoogle); err != nil {
		t.Fatalf("unlink with password: %v", err)
	}
	if n, _ := repo.CountIdentitiesByUser(context.Background(), u.ID); n != 0 {
		t.Fatalf("identity should be gone, count=%d", n)
	}
}

func TestUnlinkUnknownProvider(t *testing.T) {
	svc, repo, _ := newSocialService(t, &fakeOIDC{claims: verifiedClaims()})
	hash, _ := auth.HashPassword("password1")
	u, _ := repo.Create(context.Background(), CreateUserInput{Email: "user@example.com", PasswordHash: hash, Type: TypeStandard})
	err := svc.UnlinkIdentity(context.Background(), u.ID, ProviderGoogle)
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("expected 404 when no such identity, got %v", err)
	}
	_ = uuid.Nil
}
