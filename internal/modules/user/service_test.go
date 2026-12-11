package user

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/aiforge/aiforge/internal/modules/organization"
	"github.com/aiforge/aiforge/internal/modules/workspace"
	"github.com/aiforge/aiforge/internal/pkg/auth"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// fakeMailer records the last email sent, so tests can pull the reset token
// out of the link the same way a real user would click it.
type fakeMailer struct {
	sent int
	to   string
	body string
}

func (m *fakeMailer) Send(ctx context.Context, to, subject, body string) error {
	m.sent++
	m.to = to
	m.body = body
	return nil
}

// tokenFromBody extracts the raw reset token from a "...?token=XXX" link
// embedded in the mailer body built by Service.ForgotPassword.
func tokenFromBody(t *testing.T, body string) string {
	t.Helper()
	const marker = "token="
	i := strings.Index(body, marker)
	if i < 0 {
		t.Fatalf("no reset link found in mailer body: %q", body)
	}
	rest := body[i+len(marker):]
	end := strings.IndexAny(rest, " \n")
	if end < 0 {
		end = len(rest)
	}
	return rest[:end]
}

// fakeRepo is an in-memory Repository for unit-testing the auth service without
// a database. Password hashing uses the real argon2id implementation.
type fakeRepo struct {
	users        map[uuid.UUID]*User
	byEmail      map[string]uuid.UUID
	refresh      map[string]*RefreshToken           // by jti
	resetTokens  map[string]*PasswordResetToken     // by hash
	verifyTokens map[string]*EmailVerificationToken // by hash
	createErr    error
	getEmailErr  error
	lastLoginID  uuid.UUID
	onboarding   map[uuid.UUID]json.RawMessage

	identities  map[uuid.UUID]*Identity // by identity id
	loginStates map[string]*LoginState  // by state
	slugs       map[string]bool         // org slugs already taken (sign-up conflict sim)
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{
		users:        map[uuid.UUID]*User{},
		byEmail:      map[string]uuid.UUID{},
		refresh:      map[string]*RefreshToken{},
		resetTokens:  map[string]*PasswordResetToken{},
		verifyTokens: map[string]*EmailVerificationToken{},
		identities:   map[uuid.UUID]*Identity{},
		loginStates:  map[string]*LoginState{},
		slugs:        map[string]bool{},
	}
}

func (f *fakeRepo) Create(ctx context.Context, in CreateUserInput) (*User, error) {
	if f.createErr != nil {
		return nil, f.createErr
	}
	if _, dup := f.byEmail[in.Email]; dup {
		return nil, domerr.New(domerr.CodeConflict, "email already registered")
	}
	u := &User{
		ID: uuid.New(), Email: in.Email, DisplayName: in.DisplayName,
		Type: in.Type, Status: StatusActive, PasswordHash: in.PasswordHash,
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	f.users[u.ID] = u
	f.byEmail[u.Email] = u.ID
	return u, nil
}

func (f *fakeRepo) CreateWithOrg(ctx context.Context, in CreateUserInput, orgName, orgSlug string, provisioner OrgProvisioner) (*User, *organization.Organization, *workspace.Workspace, error) {
	u, err := f.Create(ctx, in)
	if err != nil {
		return nil, nil, nil, err
	}
	org, ws, err := provisioner.ProvisionTx(ctx, nil, u.ID, orgName, orgSlug)
	if err != nil {
		// Simulate transaction rollback: undo the in-memory user row.
		delete(f.users, u.ID)
		delete(f.byEmail, u.Email)
		return nil, nil, nil, err
	}
	return u, org, ws, nil
}

func (f *fakeRepo) GetByEmail(ctx context.Context, email string) (*User, error) {
	if f.getEmailErr != nil {
		return nil, f.getEmailErr
	}
	id, ok := f.byEmail[email]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "user not found")
	}
	cp := *f.users[id]
	return &cp, nil
}

func (f *fakeRepo) GetByID(ctx context.Context, id uuid.UUID) (*User, error) {
	u, ok := f.users[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "user not found")
	}
	cp := *u
	return &cp, nil
}

func (f *fakeRepo) UpdateLastLogin(ctx context.Context, id uuid.UUID, at time.Time) error {
	f.lastLoginID = id
	return nil
}

func (f *fakeRepo) Count(ctx context.Context) (int, error) {
	return len(f.users), nil
}

func (f *fakeRepo) GetOnboardingState(ctx context.Context, id uuid.UUID) (json.RawMessage, error) {
	if _, ok := f.users[id]; !ok {
		return nil, domerr.New(domerr.CodeNotFound, "user not found")
	}
	if f.onboarding == nil {
		return json.RawMessage("{}"), nil
	}
	raw, ok := f.onboarding[id]
	if !ok || len(raw) == 0 {
		return json.RawMessage("{}"), nil
	}
	return raw, nil
}

func (f *fakeRepo) SetOnboardingState(ctx context.Context, id uuid.UUID, state json.RawMessage) error {
	if _, ok := f.users[id]; !ok {
		return domerr.New(domerr.CodeNotFound, "user not found")
	}
	if f.onboarding == nil {
		f.onboarding = map[uuid.UUID]json.RawMessage{}
	}
	f.onboarding[id] = state
	return nil
}

func (f *fakeRepo) List(ctx context.Context, p ListParams) ([]*User, int, error) {
	p.Normalize()
	var matched []*User
	for _, u := range f.users {
		if p.Status != "" && u.Status != p.Status {
			continue
		}
		if p.Type != "" && u.Type != p.Type {
			continue
		}
		cp := *u
		matched = append(matched, &cp)
	}
	total := len(matched)
	start := p.Offset()
	if start > total {
		start = total
	}
	end := start + p.PageSize
	if end > total {
		end = total
	}
	return matched[start:end], total, nil
}

func (f *fakeRepo) CountByStatus(ctx context.Context) (map[Status]int, error) {
	out := map[Status]int{}
	for _, u := range f.users {
		out[u.Status]++
	}
	return out, nil
}

func (f *fakeRepo) SetStatus(ctx context.Context, id uuid.UUID, status Status) (*User, error) {
	u, ok := f.users[id]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "user not found")
	}
	u.Status = status
	cp := *u
	return &cp, nil
}

func (f *fakeRepo) RevokeActiveRefreshTokens(ctx context.Context, userID uuid.UUID) error {
	for _, rt := range f.refresh {
		if rt.UserID == userID && rt.Status == RefreshActive {
			rt.Status = RefreshRevoked
		}
	}
	return nil
}

func (f *fakeRepo) StoreRefreshToken(ctx context.Context, in StoreRefreshInput) error {
	if _, dup := f.refresh[in.JTI]; dup {
		return domerr.New(domerr.CodeConflict, "refresh token already exists")
	}
	f.refresh[in.JTI] = &RefreshToken{
		ID: uuid.New(), UserID: in.UserID, JTI: in.JTI, FamilyID: in.FamilyID,
		Status: RefreshActive, ExpiresAt: in.ExpiresAt, CreatedAt: time.Now(),
	}
	return nil
}

func (f *fakeRepo) GetRefreshToken(ctx context.Context, jti string) (*RefreshToken, error) {
	rt, ok := f.refresh[jti]
	if !ok {
		return nil, domerr.New(domerr.CodeNotFound, "refresh token not found")
	}
	cp := *rt
	return &cp, nil
}

func (f *fakeRepo) RevokeRefreshToken(ctx context.Context, jti string) error {
	rt, ok := f.refresh[jti]
	if !ok {
		return domerr.New(domerr.CodeNotFound, "refresh token not found")
	}
	rt.Status = RefreshRevoked
	return nil
}

func (f *fakeRepo) RevokeRefreshFamily(ctx context.Context, familyID uuid.UUID) error {
	for _, rt := range f.refresh {
		if rt.FamilyID == familyID {
			rt.Status = RefreshRevoked
		}
	}
	return nil
}

func (f *fakeRepo) CreatePasswordResetToken(ctx context.Context, in CreatePasswordResetTokenInput) (*PasswordResetToken, error) {
	t := &PasswordResetToken{
		ID: uuid.New(), UserID: in.UserID, TokenHash: in.TokenHash,
		ExpiresAt: in.ExpiresAt, CreatedAt: time.Now(),
	}
	f.resetTokens[in.TokenHash] = t
	return t, nil
}

func (f *fakeRepo) ResetPassword(ctx context.Context, tokenHash, newPasswordHash string) (uuid.UUID, error) {
	t, ok := f.resetTokens[tokenHash]
	if !ok || t.UsedAt != nil || !t.ExpiresAt.After(time.Now()) {
		return uuid.Nil, domerr.New(domerr.CodeUnauthorized, "invalid or expired reset token")
	}
	now := time.Now()
	t.UsedAt = &now
	u, ok := f.users[t.UserID]
	if !ok {
		return uuid.Nil, domerr.New(domerr.CodeNotFound, "user not found")
	}
	u.PasswordHash = newPasswordHash
	for _, rt := range f.refresh {
		if rt.UserID == t.UserID {
			rt.Status = RefreshRevoked
		}
	}
	return t.UserID, nil
}

func (f *fakeRepo) MarkEmailVerified(ctx context.Context, userID uuid.UUID) error {
	if u, ok := f.users[userID]; ok && u.EmailVerifiedAt == nil {
		now := time.Now()
		u.EmailVerifiedAt = &now
	}
	return nil
}

func (f *fakeRepo) CreateEmailVerificationToken(ctx context.Context, in CreateEmailVerificationTokenInput) (*EmailVerificationToken, error) {
	t := &EmailVerificationToken{
		ID: uuid.New(), UserID: in.UserID, TokenHash: in.TokenHash,
		ExpiresAt: in.ExpiresAt, CreatedAt: time.Now(),
	}
	f.verifyTokens[in.TokenHash] = t
	return t, nil
}

func (f *fakeRepo) VerifyEmail(ctx context.Context, tokenHash string) (uuid.UUID, error) {
	t, ok := f.verifyTokens[tokenHash]
	if !ok || t.UsedAt != nil || !t.ExpiresAt.After(time.Now()) {
		return uuid.Nil, domerr.New(domerr.CodeUnauthorized, "invalid or expired verification token")
	}
	now := time.Now()
	t.UsedAt = &now
	u, ok := f.users[t.UserID]
	if !ok {
		return uuid.Nil, domerr.New(domerr.CodeNotFound, "user not found")
	}
	if u.EmailVerifiedAt == nil {
		u.EmailVerifiedAt = &now
	}
	return t.UserID, nil
}

// --- Social login fakeRepo methods (P-016) ---

func (f *fakeRepo) findIdentity(provider IdentityProvider, subject string) *Identity {
	for _, i := range f.identities {
		if i.Provider == provider && i.ProviderSubject == subject {
			return i
		}
	}
	return nil
}

func (f *fakeRepo) GetIdentity(ctx context.Context, provider IdentityProvider, subject string) (*Identity, error) {
	if i := f.findIdentity(provider, subject); i != nil {
		cp := *i
		return &cp, nil
	}
	return nil, domerr.New(domerr.CodeNotFound, "identity not found")
}

func (f *fakeRepo) CreateIdentity(ctx context.Context, userID uuid.UUID, provider IdentityProvider, subject, email string) (*Identity, error) {
	if f.findIdentity(provider, subject) != nil {
		return nil, domerr.New(domerr.CodeConflict, "identity already linked")
	}
	i := &Identity{
		ID: uuid.New(), UserID: userID, Provider: provider, ProviderSubject: subject,
		Email: email, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	f.identities[i.ID] = i
	return i, nil
}

func (f *fakeRepo) UpdateIdentityEmail(ctx context.Context, id uuid.UUID, email string) error {
	if i, ok := f.identities[id]; ok {
		i.Email = email
	}
	return nil
}

func (f *fakeRepo) ListIdentitiesByUser(ctx context.Context, userID uuid.UUID) ([]*Identity, error) {
	out := []*Identity{}
	for _, i := range f.identities {
		if i.UserID == userID {
			cp := *i
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (f *fakeRepo) SoftDeleteIdentity(ctx context.Context, userID uuid.UUID, provider IdentityProvider) error {
	for id, i := range f.identities {
		if i.UserID == userID && i.Provider == provider {
			delete(f.identities, id)
			return nil
		}
	}
	return domerr.New(domerr.CodeNotFound, "identity not found")
}

func (f *fakeRepo) CountIdentitiesByUser(ctx context.Context, userID uuid.UUID) (int, error) {
	n := 0
	for _, i := range f.identities {
		if i.UserID == userID {
			n++
		}
	}
	return n, nil
}

func (f *fakeRepo) CreateUserWithIdentityAndOrg(ctx context.Context, in CreateUserInput, identity IdentityInput, orgName, orgSlug string, provisioner OrgProvisioner) (*User, *organization.Organization, *workspace.Workspace, error) {
	u, err := f.Create(ctx, in)
	if err != nil {
		return nil, nil, nil, err
	}
	ident, err := f.CreateIdentity(ctx, u.ID, identity.Provider, identity.Subject, identity.Email)
	if err != nil {
		delete(f.users, u.ID)
		delete(f.byEmail, u.Email)
		return nil, nil, nil, err
	}
	org, ws, err := provisioner.ProvisionTx(ctx, nil, u.ID, orgName, orgSlug)
	if err != nil {
		// Simulate rollback of user + identity.
		delete(f.users, u.ID)
		delete(f.byEmail, u.Email)
		delete(f.identities, ident.ID)
		return nil, nil, nil, err
	}
	return u, org, ws, nil
}

func (f *fakeRepo) CreateLoginState(ctx context.Context, st LoginState) error {
	if _, dup := f.loginStates[st.State]; dup {
		return domerr.New(domerr.CodeConflict, "state already exists")
	}
	cp := st
	f.loginStates[st.State] = &cp
	return nil
}

func (f *fakeRepo) ConsumeLoginState(ctx context.Context, state string) (*LoginState, error) {
	st, ok := f.loginStates[state]
	if !ok || !st.ExpiresAt.After(time.Now()) {
		return nil, domerr.New(domerr.CodeUnauthorized, "invalid or expired state")
	}
	delete(f.loginStates, state)
	cp := *st
	return &cp, nil
}

func (f *fakeRepo) SweepLoginStates(ctx context.Context) error {
	for k, st := range f.loginStates {
		if !st.ExpiresAt.After(time.Now()) {
			delete(f.loginStates, k)
		}
	}
	return nil
}

// fakeOrgProvisioner is an in-memory OrgProvisioner for unit-testing
// self-serve registration (P-109) without a database. It simulates the
// slug-uniqueness constraint enforced by organizations.slug so tests can
// exercise the conflict/rollback path.
type fakeOrgProvisioner struct {
	calls    []provisionCall
	slugs    map[string]bool
	failWith error
}

type provisionCall struct {
	userID     uuid.UUID
	name, slug string
}

func newFakeOrgProvisioner() *fakeOrgProvisioner {
	return &fakeOrgProvisioner{slugs: map[string]bool{}}
}

func (p *fakeOrgProvisioner) ProvisionTx(ctx context.Context, tx pgx.Tx, userID uuid.UUID, name, slug string) (*organization.Organization, *workspace.Workspace, error) {
	if p.failWith != nil {
		return nil, nil, p.failWith
	}
	if p.slugs[slug] {
		return nil, nil, domerr.New(domerr.CodeConflict, "slug already exists")
	}
	p.slugs[slug] = true
	p.calls = append(p.calls, provisionCall{userID: userID, name: name, slug: slug})
	org := &organization.Organization{
		ID: uuid.New(), Name: name, Slug: slug, Status: organization.StatusActive, Config: map[string]any{},
	}
	ws := &workspace.Workspace{
		ID: uuid.New(), OrganizationID: org.ID, Name: "Default", Slug: "default",
		Status: workspace.StatusActive, Config: map[string]any{},
	}
	return org, ws, nil
}

func newTestService(t *testing.T) (*Service, *fakeRepo) {
	t.Helper()
	tm := auth.New("test-secret", time.Minute, time.Hour)
	repo := newFakeRepo()
	svc := NewService(repo, tm)
	svc.SetOrgProvisioner(newFakeOrgProvisioner())
	return svc, repo
}

func TestRegisterValidation(t *testing.T) {
	ctx := context.Background()
	svc, _ := newTestService(t)
	cases := []struct {
		name string
		in   RegisterInput
	}{
		{"bad email", RegisterInput{Email: "no-at", Password: "longenough", OrganizationName: "Acme"}},
		{"short password", RegisterInput{Email: "a@b.com", Password: "short", OrganizationName: "Acme"}},
		{"missing organization name", RegisterInput{Email: "a@b.com", Password: "longenough"}},
		{"invalid organization slug", RegisterInput{
			Email: "a@b.com", Password: "longenough", OrganizationName: "Acme", OrganizationSlug: "a",
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := svc.Register(ctx, c.in)
			de := domerr.As(err)
			if de == nil || de.Code != domerr.CodeInvalidInput {
				t.Fatalf("expected invalid_input, got %v", err)
			}
		})
	}
}

func TestRegisterAndLogin(t *testing.T) {
	ctx := context.Background()
	svc, repo := newTestService(t)
	res, err := svc.Register(ctx, RegisterInput{
		Email: "alice@example.com", Password: "password1", DisplayName: "Alice",
		OrganizationName: "Alice Inc",
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	// A fresh registration is unverified; verify before logging in (P-019).
	verifyUser(repo, "alice@example.com")
	if !strings.HasPrefix(res.User.PasswordHash, "$argon2id$") {
		t.Errorf("password not hashed with argon2id: %q", res.User.PasswordHash)
	}
	if res.Organization == nil || res.Organization.Slug != "alice-inc" {
		t.Errorf("expected organization slugified from name, got %+v", res.Organization)
	}
	if res.Organization.Status != organization.StatusActive {
		t.Errorf("organization status = %q, want active", res.Organization.Status)
	}
	if res.Workspace == nil || res.Workspace.OrganizationID != res.Organization.ID {
		t.Errorf("expected a default workspace scoped to the new org, got %+v", res.Workspace)
	}

	pair, err := svc.Login(ctx, LoginInput{Email: "alice@example.com", Password: "password1"})
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if pair.AccessToken == "" || pair.RefreshToken == "" {
		t.Fatal("expected non-empty tokens")
	}
	if pair.User.ID != res.User.ID {
		t.Errorf("pair user id mismatch")
	}
}

// TestRegisterOrgSlugConflictRollsBackUser verifies that a slug conflict
// during organization provisioning rolls back the whole registration: the
// user must not be left behind able to log in with no organization.
func TestRegisterOrgSlugConflictRollsBackUser(t *testing.T) {
	ctx := context.Background()
	tm := auth.New("test-secret", time.Minute, time.Hour)
	repo := newFakeRepo()
	svc := NewService(repo, tm)
	provisioner := newFakeOrgProvisioner()
	provisioner.slugs["taken"] = true
	svc.SetOrgProvisioner(provisioner)

	_, err := svc.Register(ctx, RegisterInput{
		Email: "frank@example.com", Password: "password1",
		OrganizationName: "Frank Co", OrganizationSlug: "taken",
	})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("expected conflict, got %v", err)
	}
	if _, err := repo.GetByEmail(ctx, "frank@example.com"); err == nil {
		t.Fatal("expected user to be rolled back on org slug conflict")
	}
}

// TestRegisterGrantsOrgAdminScopedToNewOrg verifies the provisioner is
// invoked with the registered user's id and the resolved org name/slug, which
// is how org_admin ends up scoped to only the new organization.
func TestRegisterGrantsOrgAdminScopedToNewOrg(t *testing.T) {
	ctx := context.Background()
	tm := auth.New("test-secret", time.Minute, time.Hour)
	repo := newFakeRepo()
	svc := NewService(repo, tm)
	provisioner := newFakeOrgProvisioner()
	svc.SetOrgProvisioner(provisioner)

	res, err := svc.Register(ctx, RegisterInput{
		Email: "grace@example.com", Password: "password1", OrganizationName: "Grace Labs",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(provisioner.calls) != 1 {
		t.Fatalf("expected exactly one ProvisionTx call, got %d", len(provisioner.calls))
	}
	call := provisioner.calls[0]
	if call.userID != res.User.ID || call.name != "Grace Labs" || call.slug != "grace-labs" {
		t.Errorf("unexpected provision call: %+v", call)
	}
}

func TestLoginWrongPassword(t *testing.T) {
	ctx := context.Background()
	svc, _ := newTestService(t)
	if _, err := svc.Register(ctx, RegisterInput{Email: "bob@example.com", Password: "password1", OrganizationName: "Bob LLC"}); err != nil {
		t.Fatal(err)
	}
	_, err := svc.Login(ctx, LoginInput{Email: "bob@example.com", Password: "wrong"})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeUnauthorized {
		t.Fatalf("expected unauthorized, got %v", err)
	}
}

func TestLoginUnknownUserNoLeak(t *testing.T) {
	ctx := context.Background()
	svc, _ := newTestService(t)
	_, err := svc.Login(ctx, LoginInput{Email: "nobody@example.com", Password: "whatever1"})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeUnauthorized {
		t.Fatalf("expected unauthorized, got %v", err)
	}
}

// TestLoginDBErrorIsNotMaskedAs401 guards against a transient DB failure
// (connection timeout, pool exhaustion) being reported to the client as a
// bogus "invalid email or password" — only a genuine not-found should map to
// 401; any other error must surface as 500 so the real cause is visible.
func TestLoginDBErrorIsNotMaskedAs401(t *testing.T) {
	ctx := context.Background()
	svc, repo := newTestService(t)
	if _, err := svc.Register(ctx, RegisterInput{Email: "dave@example.com", Password: "password1", OrganizationName: "Dave LLC"}); err != nil {
		t.Fatal(err)
	}
	repo.getEmailErr = errors.New("connection reset by peer")

	_, err := svc.Login(ctx, LoginInput{Email: "dave@example.com", Password: "password1"})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeInternal {
		t.Fatalf("expected internal error, got %v", err)
	}
}

func TestRefreshRotationInvalidatesOld(t *testing.T) {
	ctx := context.Background()
	svc, repo := newTestService(t)
	if _, err := svc.Register(ctx, RegisterInput{Email: "carol@example.com", Password: "password1", OrganizationName: "Carol Co"}); err != nil {
		t.Fatal(err)
	}
	verifyUser(repo, "carol@example.com")
	pair, err := svc.Login(ctx, LoginInput{Email: "carol@example.com", Password: "password1"})
	if err != nil {
		t.Fatal(err)
	}
	pair2, err := svc.Refresh(ctx, pair.RefreshToken)
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if pair2.RefreshToken == pair.RefreshToken {
		t.Fatal("refresh token did not rotate")
	}
	// Reusing the old (rotated) token must fail and revoke the family.
	_, err = svc.Refresh(ctx, pair.RefreshToken)
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeUnauthorized {
		t.Fatalf("expected unauthorized on rotated token reuse, got %v", err)
	}
	// The new token is now also revoked (family revoked).
	_, err = svc.Refresh(ctx, pair2.RefreshToken)
	de = domerr.As(err)
	if de == nil || de.Code != domerr.CodeUnauthorized {
		t.Fatalf("expected family revoked after reuse, got %v", err)
	}
}

func TestRefreshRejectsAccessToken(t *testing.T) {
	ctx := context.Background()
	svc, repo := newTestService(t)
	if _, err := svc.Register(ctx, RegisterInput{Email: "dan@example.com", Password: "password1", OrganizationName: "Dan Corp"}); err != nil {
		t.Fatal(err)
	}
	verifyUser(repo, "dan@example.com")
	pair, err := svc.Login(ctx, LoginInput{Email: "dan@example.com", Password: "password1"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.Refresh(ctx, pair.AccessToken)
	if err == nil {
		t.Fatal("expected error when using access token as refresh")
	}
}

func TestLogoutRevokesRefresh(t *testing.T) {
	ctx := context.Background()
	svc, repo := newTestService(t)
	if _, err := svc.Register(ctx, RegisterInput{Email: "eve@example.com", Password: "password1", OrganizationName: "Eve Systems"}); err != nil {
		t.Fatal(err)
	}
	verifyUser(repo, "eve@example.com")
	pair, err := svc.Login(ctx, LoginInput{Email: "eve@example.com", Password: "password1"})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Logout(ctx, pair.RefreshToken); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if _, err := svc.Refresh(ctx, pair.RefreshToken); err == nil {
		t.Fatal("refresh after logout should fail")
	}
}

// fakeAssigner records AssignPlatformAdmin calls.
type fakeAssigner struct {
	called   bool
	userIDs  []uuid.UUID
	failWith error
}

func (a *fakeAssigner) AssignPlatformAdmin(ctx context.Context, userID uuid.UUID) error {
	a.called = true
	a.userIDs = append(a.userIDs, userID)
	return a.failWith
}

func TestRegisterBootstrapsFirstUserAsAdmin(t *testing.T) {
	ctx := context.Background()
	tm := auth.New("test-secret", time.Minute, time.Hour)
	repo := newFakeRepo()
	svc := NewService(repo, tm)
	svc.SetOrgProvisioner(newFakeOrgProvisioner())
	assigner := &fakeAssigner{}
	svc.SetRoleAssigner(assigner)

	res1, err := svc.Register(ctx, RegisterInput{Email: "first@example.com", Password: "password1", OrganizationName: "First Org"})
	if err != nil {
		t.Fatal(err)
	}
	if !assigner.called || len(assigner.userIDs) != 1 || assigner.userIDs[0] != res1.User.ID {
		t.Fatalf("first user should be bootstrapped as admin, got called=%v ids=%v", assigner.called, assigner.userIDs)
	}

	// Second user must NOT be bootstrapped.
	assigner.called = false
	assigner.userIDs = nil
	if _, err := svc.Register(ctx, RegisterInput{Email: "second@example.com", Password: "password1", OrganizationName: "Second Org"}); err != nil {
		t.Fatal(err)
	}
	if assigner.called {
		t.Fatal("second user should not be bootstrapped as admin")
	}
}

func TestForgotPasswordUnknownEmailNoLeak(t *testing.T) {
	ctx := context.Background()
	svc, _ := newTestService(t)
	m := &fakeMailer{}
	svc.SetMailer(m)

	if err := svc.ForgotPassword(ctx, "nobody@example.com"); err != nil {
		t.Fatalf("unknown email must not error, got %v", err)
	}
	if m.sent != 0 {
		t.Fatalf("no mail should be sent for an unknown email, sent=%d", m.sent)
	}
}

func TestForgotPasswordInvalidEmailFormat(t *testing.T) {
	ctx := context.Background()
	svc, _ := newTestService(t)
	err := svc.ForgotPassword(ctx, "not-an-email")
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeInvalidInput {
		t.Fatalf("expected invalid_input for malformed email, got %v", err)
	}
}

func TestForgotPasswordInactiveAccountNoLeak(t *testing.T) {
	ctx := context.Background()
	svc, repo := newTestService(t)
	m := &fakeMailer{}

	res, err := svc.Register(ctx, RegisterInput{Email: "sus@example.com", Password: "password1", OrganizationName: "Sus Org"})
	if err != nil {
		t.Fatal(err)
	}
	// Set the mailer only after register so the P-019 verification email does
	// not count toward this test's forgot-password mail assertion.
	svc.SetMailer(m)
	repo.users[res.User.ID].Status = StatusSuspended

	if err := svc.ForgotPassword(ctx, "sus@example.com"); err != nil {
		t.Fatalf("suspended account must not error, got %v", err)
	}
	if m.sent != 0 {
		t.Fatalf("no mail should be sent for a non-active account, sent=%d", m.sent)
	}
}

func TestForgotPasswordAndResetEndToEnd(t *testing.T) {
	ctx := context.Background()
	svc, repo := newTestService(t)
	m := &fakeMailer{}
	svc.SetFrontendURL("https://app.example.com")

	if _, err := svc.Register(ctx, RegisterInput{Email: "frank@example.com", Password: "password1", OrganizationName: "Frank Co"}); err != nil {
		t.Fatal(err)
	}
	// Verify before login and attach the mailer only afterward, so the P-019
	// verification email does not pollute the forgot-password mail assertion.
	verifyUser(repo, "frank@example.com")
	svc.SetMailer(m)
	oldPair, err := svc.Login(ctx, LoginInput{Email: "frank@example.com", Password: "password1"})
	if err != nil {
		t.Fatal(err)
	}

	if err := svc.ForgotPassword(ctx, "frank@example.com"); err != nil {
		t.Fatalf("ForgotPassword: %v", err)
	}
	if m.sent != 1 || m.to != "frank@example.com" {
		t.Fatalf("expected exactly one mail to frank@example.com, got sent=%d to=%q", m.sent, m.to)
	}
	token := tokenFromBody(t, m.body)

	if err := svc.ResetPassword(ctx, token, "newpassword1"); err != nil {
		t.Fatalf("ResetPassword: %v", err)
	}

	// Old password no longer works, new one does.
	if _, err := svc.Login(ctx, LoginInput{Email: "frank@example.com", Password: "password1"}); err == nil {
		t.Fatal("old password should be rejected after reset")
	}
	if _, err := svc.Login(ctx, LoginInput{Email: "frank@example.com", Password: "newpassword1"}); err != nil {
		t.Fatalf("new password should work after reset, got %v", err)
	}

	// The refresh token issued before the reset must be revoked (all
	// sessions end on password reset, not just the compromised one).
	if _, err := svc.Refresh(ctx, oldPair.RefreshToken); err == nil {
		t.Fatal("refresh token from before the reset should be revoked")
	}

	// The reset token itself is single-use.
	if err := svc.ResetPassword(ctx, token, "anotherpassword1"); err == nil {
		t.Fatal("reusing a consumed reset token should fail")
	}
}

func TestResetPasswordExpiredToken(t *testing.T) {
	ctx := context.Background()
	svc, repo := newTestService(t)
	m := &fakeMailer{}
	svc.SetMailer(m)

	res, err := svc.Register(ctx, RegisterInput{Email: "grace@example.com", Password: "password1", OrganizationName: "Grace Inc"})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.ForgotPassword(ctx, "grace@example.com"); err != nil {
		t.Fatal(err)
	}
	token := tokenFromBody(t, m.body)

	// Force the stored token into the past to simulate expiry.
	for _, rt := range repo.resetTokens {
		if rt.UserID == res.User.ID {
			rt.ExpiresAt = time.Now().Add(-time.Minute)
		}
	}

	err = svc.ResetPassword(ctx, token, "newpassword1")
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeUnauthorized {
		t.Fatalf("expected unauthorized for expired token, got %v", err)
	}
}

func TestResetPasswordUnknownToken(t *testing.T) {
	ctx := context.Background()
	svc, _ := newTestService(t)
	err := svc.ResetPassword(ctx, "not-a-real-token", "newpassword1")
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeUnauthorized {
		t.Fatalf("expected unauthorized for unknown token, got %v", err)
	}
}

func TestResetPasswordShortPasswordRejected(t *testing.T) {
	ctx := context.Background()
	svc, _ := newTestService(t)
	m := &fakeMailer{}
	svc.SetMailer(m)
	if _, err := svc.Register(ctx, RegisterInput{Email: "hank@example.com", Password: "password1", OrganizationName: "Hank LLC"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.ForgotPassword(ctx, "hank@example.com"); err != nil {
		t.Fatal(err)
	}
	token := tokenFromBody(t, m.body)

	err := svc.ResetPassword(ctx, token, "short")
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeInvalidInput {
		t.Fatalf("expected invalid_input for short password, got %v", err)
	}
}

func seedActiveUser(f *fakeRepo, email string) *User {
	now := time.Now()
	u := &User{
		ID: uuid.New(), Email: email, DisplayName: email, Type: TypeStandard,
		Status: StatusActive, EmailVerifiedAt: &now, CreatedAt: now, UpdatedAt: now,
	}
	f.users[u.ID] = u
	f.byEmail[email] = u.ID
	return u
}

// verifyUser marks a just-registered user's email verified in the fake repo, so
// tests exercising post-verification flows (login/refresh/reset) don't have to
// round-trip a real token. Mirrors what clicking the emailed link does.
func verifyUser(f *fakeRepo, email string) {
	if id, ok := f.byEmail[email]; ok {
		now := time.Now()
		f.users[id].EmailVerifiedAt = &now
	}
}

func TestSuspendRevokesActiveSessions(t *testing.T) {
	ctx := context.Background()
	svc, repo := newTestService(t)
	u := seedActiveUser(repo, "sam@example.com")
	repo.refresh["jti1"] = &RefreshToken{ID: uuid.New(), UserID: u.ID, JTI: "jti1", Status: RefreshActive}

	got, err := svc.Suspend(ctx, u.ID)
	if err != nil {
		t.Fatalf("suspend: %v", err)
	}
	if got.Status != StatusSuspended {
		t.Fatalf("status = %s, want suspended", got.Status)
	}
	if repo.refresh["jti1"].Status != RefreshRevoked {
		t.Fatal("expected active refresh token revoked on suspend")
	}
}

func TestSuspendAlreadySuspendedConflict(t *testing.T) {
	ctx := context.Background()
	svc, repo := newTestService(t)
	u := seedActiveUser(repo, "deb@example.com")
	if _, err := svc.Suspend(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	_, err := svc.Suspend(ctx, u.ID)
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeConflict {
		t.Fatalf("expected conflict re-suspending, got %v", err)
	}
}

func TestReactivateOnlyFromInactive(t *testing.T) {
	ctx := context.Background()
	svc, repo := newTestService(t)
	u := seedActiveUser(repo, "ron@example.com")
	// active -> reactivate is a no-op transition => conflict
	if _, err := svc.Reactivate(ctx, u.ID); domerr.As(err) == nil {
		t.Fatal("expected conflict reactivating an active user")
	}
	if _, err := svc.Suspend(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	got, err := svc.Reactivate(ctx, u.ID)
	if err != nil {
		t.Fatalf("reactivate: %v", err)
	}
	if got.Status != StatusActive {
		t.Fatalf("status = %s, want active", got.Status)
	}
}

func TestListFilterByStatus(t *testing.T) {
	ctx := context.Background()
	svc, repo := newTestService(t)
	a := seedActiveUser(repo, "a@example.com")
	seedActiveUser(repo, "b@example.com")
	if _, err := svc.Suspend(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	users, total, err := svc.List(ctx, ListParams{Status: StatusSuspended})
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(users) != 1 || users[0].Status != StatusSuspended {
		t.Fatalf("expected 1 suspended user, got total=%d len=%d", total, len(users))
	}
}

func TestListInvalidStatusRejected(t *testing.T) {
	svc, _ := newTestService(t)
	_, _, err := svc.List(context.Background(), ListParams{Status: "bogus"})
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeInvalidInput {
		t.Fatalf("expected invalid_input, got %v", err)
	}
}

// fakeSeeder records SeedTemplate calls for the picker path (P-018 rework).
type fakeSeedCall struct {
	ws, uid uuid.UUID
	key     string
}

type fakeSeeder struct {
	mu       sync.Mutex
	calls    []fakeSeedCall
	failWith error
	result   SeededTemplate
}

func newFakeSeeder() *fakeSeeder {
	return &fakeSeeder{result: SeededTemplate{
		SolutionID: uuid.New(), CapabilityID: uuid.New(),
		DatasetID: uuid.New(), FeatureSetID: uuid.New(),
	}}
}

// KnownTemplate accepts the real customer_intelligence key so tests exercise
// both the valid and unknown paths.
func (f *fakeSeeder) KnownTemplate(key string) bool { return key == "customer_intelligence" }

func (f *fakeSeeder) SeedTemplate(_ context.Context, ws, uid uuid.UUID, key string) (SeededTemplate, error) {
	f.mu.Lock()
	f.calls = append(f.calls, fakeSeedCall{ws: ws, uid: uid, key: key})
	f.mu.Unlock()
	if f.failWith != nil {
		return SeededTemplate{}, f.failWith
	}
	return f.result, nil
}

func (f *fakeSeeder) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// TestRegisterDoesNotSeed proves registration no longer seeds sample data (the
// user picks a template on first login instead).
func TestRegisterDoesNotSeed(t *testing.T) {
	svc, _ := newTestService(t)
	seeder := newFakeSeeder()
	svc.SetOnboardingSeeder(seeder)
	if _, err := svc.Register(context.Background(), RegisterInput{
		Email: "seed@example.com", Password: "password1", OrganizationName: "Seed Co",
	}); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if n := seeder.callCount(); n != 0 {
		t.Fatalf("expected no seed on register, got %d calls", n)
	}
}

func TestChooseTemplateSeedsAndRecords(t *testing.T) {
	svc, _ := newTestService(t)
	seeder := newFakeSeeder()
	svc.SetOnboardingSeeder(seeder)
	res, err := svc.Register(context.Background(), RegisterInput{
		Email: "pick@example.com", Password: "password1", OrganizationName: "Pick Co",
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	state, err := svc.ChooseTemplate(context.Background(), res.User.ID, res.Workspace.ID, "customer_intelligence")
	if err != nil {
		t.Fatalf("ChooseTemplate: %v", err)
	}
	if seeder.callCount() != 1 {
		t.Fatalf("expected one seed call, got %d", seeder.callCount())
	}
	got := seeder.calls[0]
	if got.ws != res.Workspace.ID || got.uid != res.User.ID || got.key != "customer_intelligence" {
		t.Fatalf("seed called with %+v; want ws %v user %v key customer_intelligence", got, res.Workspace.ID, res.User.ID)
	}
	if state["welcome_dismissed"] != true {
		t.Fatalf("expected welcome_dismissed true, got %v", state["welcome_dismissed"])
	}
	tpl, ok := state["template"].(map[string]any)
	if !ok {
		t.Fatalf("expected template block, got %T", state["template"])
	}
	if tpl["key"] != "customer_intelligence" || tpl["solution_id"] != seeder.result.SolutionID.String() {
		t.Fatalf("template block wrong: %+v", tpl)
	}
}

func TestChooseTemplateIdempotent(t *testing.T) {
	svc, _ := newTestService(t)
	seeder := newFakeSeeder()
	svc.SetOnboardingSeeder(seeder)
	res, err := svc.Register(context.Background(), RegisterInput{
		Email: "idem@example.com", Password: "password1", OrganizationName: "Idem Co",
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	for i := 0; i < 2; i++ {
		if _, err := svc.ChooseTemplate(context.Background(), res.User.ID, res.Workspace.ID, "customer_intelligence"); err != nil {
			t.Fatalf("ChooseTemplate #%d: %v", i, err)
		}
	}
	if seeder.callCount() != 1 {
		t.Fatalf("expected exactly one seed across two calls, got %d", seeder.callCount())
	}
}

func TestChooseTemplateUnknownKey(t *testing.T) {
	svc, _ := newTestService(t)
	seeder := newFakeSeeder()
	svc.SetOnboardingSeeder(seeder)
	res, err := svc.Register(context.Background(), RegisterInput{
		Email: "bad@example.com", Password: "password1", OrganizationName: "Bad Co",
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	_, err = svc.ChooseTemplate(context.Background(), res.User.ID, res.Workspace.ID, "nope")
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeInvalidInput {
		t.Fatalf("expected invalid_input for unknown key, got %v", err)
	}
	if seeder.callCount() != 0 {
		t.Fatalf("expected no seed for unknown key, got %d", seeder.callCount())
	}
}

func TestChooseTemplateSeedFailureNotPersisted(t *testing.T) {
	svc, _ := newTestService(t)
	seeder := newFakeSeeder()
	seeder.failWith = errors.New("minio down")
	svc.SetOnboardingSeeder(seeder)
	res, err := svc.Register(context.Background(), RegisterInput{
		Email: "fail@example.com", Password: "password1", OrganizationName: "Fail Co",
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if _, err := svc.ChooseTemplate(context.Background(), res.User.ID, res.Workspace.ID, "customer_intelligence"); err == nil {
		t.Fatal("expected error when seeding fails")
	}
	// State must not record a template, so a retry re-seeds.
	state, err := svc.GetOnboarding(context.Background(), res.User.ID)
	if err != nil {
		t.Fatalf("GetOnboarding: %v", err)
	}
	if _, ok := state["template"]; ok {
		t.Fatalf("template must not be persisted after a failed seed, got %+v", state)
	}
}

func TestOnboardingStateMerge(t *testing.T) {
	svc, repo := newTestService(t)
	u, err := repo.Create(context.Background(), CreateUserInput{Email: "ob@example.com", Type: TypeStandard})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	ctx := context.Background()

	// Default is empty.
	st, err := svc.GetOnboarding(ctx, u.ID)
	if err != nil || len(st) != 0 {
		t.Fatalf("default onboarding = %v, %v; want empty map", st, err)
	}

	// First patch: dismiss welcome + mark step 1.
	if _, err := svc.UpdateOnboarding(ctx, u.ID, map[string]any{
		"welcome_dismissed": true,
		"steps":             map[string]any{"1": true},
	}); err != nil {
		t.Fatalf("update 1: %v", err)
	}
	// Second patch: mark step 2 — must not clear step 1 or welcome_dismissed.
	merged, err := svc.UpdateOnboarding(ctx, u.ID, map[string]any{
		"steps": map[string]any{"2": true},
	})
	if err != nil {
		t.Fatalf("update 2: %v", err)
	}
	if merged["welcome_dismissed"] != true {
		t.Fatalf("welcome_dismissed lost after step merge: %v", merged)
	}
	steps, ok := merged["steps"].(map[string]any)
	if !ok || steps["1"] != true || steps["2"] != true {
		t.Fatalf("steps not deep-merged: %v", merged["steps"])
	}
}

// --- Email verification (P-019) ---------------------------------------------

// registerWithMailer registers a user with a mailer attached from the start, so
// the emitted verification email (and its token) can be inspected. Returns the
// mailer capturing the last message.
func registerWithMailer(t *testing.T, svc *Service, email, org string) *fakeMailer {
	t.Helper()
	m := &fakeMailer{}
	svc.SetMailer(m)
	svc.SetFrontendURL("https://app.example.com")
	if _, err := svc.Register(context.Background(), RegisterInput{
		Email: email, Password: "password1", OrganizationName: org,
	}); err != nil {
		t.Fatalf("Register: %v", err)
	}
	return m
}

func TestRegisterCreatesUnverifiedAndSendsLink(t *testing.T) {
	svc, repo := newTestService(t)
	m := registerWithMailer(t, svc, "newbie@example.com", "Newbie Co")

	u, err := repo.GetByEmail(context.Background(), "newbie@example.com")
	if err != nil {
		t.Fatalf("GetByEmail: %v", err)
	}
	if u.EmailVerifiedAt != nil {
		t.Fatal("a fresh registration must be unverified")
	}
	if m.sent != 1 || m.to != "newbie@example.com" {
		t.Fatalf("expected one verification email to the new user, sent=%d to=%q", m.sent, m.to)
	}
	if !strings.Contains(m.body, "/verify-email?token=") {
		t.Fatalf("verification email missing verify link: %q", m.body)
	}
}

func TestLoginBlockedUntilVerified(t *testing.T) {
	svc, _ := newTestService(t)
	registerWithMailer(t, svc, "pending@example.com", "Pending Co")

	_, err := svc.Login(context.Background(), LoginInput{Email: "pending@example.com", Password: "password1"})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeEmailUnverified {
		t.Fatalf("expected email_unverified, got %v", err)
	}
}

func TestLoginUnverifiedWrongPasswordStillUnauthorized(t *testing.T) {
	// The verification gate must sit AFTER the password check, so a wrong
	// password never reveals whether the account is verified.
	svc, _ := newTestService(t)
	registerWithMailer(t, svc, "probe@example.com", "Probe Co")

	_, err := svc.Login(context.Background(), LoginInput{Email: "probe@example.com", Password: "wrongpass"})
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeUnauthorized {
		t.Fatalf("wrong password on unverified account must be unauthorized (not email_unverified), got %v", err)
	}
}

func TestVerifyEmailThenLogin(t *testing.T) {
	ctx := context.Background()
	svc, _ := newTestService(t)
	m := registerWithMailer(t, svc, "vic@example.com", "Vic Co")

	token := tokenFromBody(t, m.body)
	if err := svc.VerifyEmail(ctx, token); err != nil {
		t.Fatalf("VerifyEmail: %v", err)
	}
	if _, err := svc.Login(ctx, LoginInput{Email: "vic@example.com", Password: "password1"}); err != nil {
		t.Fatalf("login after verify: %v", err)
	}
}

func TestVerifyEmailSingleUse(t *testing.T) {
	ctx := context.Background()
	svc, _ := newTestService(t)
	m := registerWithMailer(t, svc, "single@example.com", "Single Co")
	token := tokenFromBody(t, m.body)

	if err := svc.VerifyEmail(ctx, token); err != nil {
		t.Fatalf("first verify: %v", err)
	}
	err := svc.VerifyEmail(ctx, token)
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeUnauthorized {
		t.Fatalf("reusing a consumed verification token must fail, got %v", err)
	}
}

func TestVerifyEmailExpiredToken(t *testing.T) {
	ctx := context.Background()
	svc, repo := newTestService(t)
	svc.SetEmailVerificationTokenTTL(time.Hour)
	m := registerWithMailer(t, svc, "old@example.com", "Old Co")
	token := tokenFromBody(t, m.body)

	// Force the stored token into the past.
	for _, vt := range repo.verifyTokens {
		vt.ExpiresAt = time.Now().Add(-time.Minute)
	}
	err := svc.VerifyEmail(ctx, token)
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeUnauthorized {
		t.Fatalf("expired verification token must fail, got %v", err)
	}
}

func TestVerifyEmailUnknownAndEmptyToken(t *testing.T) {
	ctx := context.Background()
	svc, _ := newTestService(t)
	for _, tok := range []string{"", "not-a-real-token"} {
		err := svc.VerifyEmail(ctx, tok)
		de := domerr.As(err)
		if de == nil || de.Code != domerr.CodeUnauthorized {
			t.Fatalf("token %q: expected unauthorized, got %v", tok, err)
		}
	}
}

func TestResendVerificationSendsFreshLink(t *testing.T) {
	ctx := context.Background()
	svc, _ := newTestService(t)
	registerWithMailer(t, svc, "again@example.com", "Again Co") // first (verification) email

	m := &fakeMailer{}
	svc.SetMailer(m) // swap in a clean mailer to observe only the resend
	if err := svc.ResendVerification(ctx, "again@example.com"); err != nil {
		t.Fatalf("ResendVerification: %v", err)
	}
	if m.sent != 1 || m.to != "again@example.com" || !strings.Contains(m.body, "/verify-email?token=") {
		t.Fatalf("expected a fresh verification link, sent=%d to=%q body=%q", m.sent, m.to, m.body)
	}
}

func TestResendVerificationNoEnumeration(t *testing.T) {
	ctx := context.Background()
	svc, repo := newTestService(t)

	// Unknown email → no error, no mail.
	m := &fakeMailer{}
	svc.SetMailer(m)
	if err := svc.ResendVerification(ctx, "nobody@example.com"); err != nil {
		t.Fatalf("unknown email must not error, got %v", err)
	}
	if m.sent != 0 {
		t.Fatalf("no mail for an unknown email, sent=%d", m.sent)
	}

	// Already-verified account → same generic no-op, no mail.
	u := seedActiveUser(repo, "done@example.com") // seeded verified
	_ = u
	if err := svc.ResendVerification(ctx, "done@example.com"); err != nil {
		t.Fatalf("verified account must not error, got %v", err)
	}
	if m.sent != 0 {
		t.Fatalf("no mail for an already-verified account, sent=%d", m.sent)
	}

	// Malformed email → invalid_input.
	err := svc.ResendVerification(ctx, "not-an-email")
	de := domerr.As(err)
	if de == nil || de.Code != domerr.CodeInvalidInput {
		t.Fatalf("malformed email should be invalid_input, got %v", err)
	}
}
