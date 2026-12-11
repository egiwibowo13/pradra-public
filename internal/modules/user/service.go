package user

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/organization"
	"github.com/aiforge/aiforge/internal/pkg/auth"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
	"github.com/aiforge/aiforge/internal/pkg/mailer"
)

// minPasswordLength is the minimum acceptable password length.
const minPasswordLength = 8

// defaultPasswordResetTokenTTL is used when SetPasswordResetTokenTTL is never
// called or called with a non-positive value.
const defaultPasswordResetTokenTTL = 30 * time.Minute

// resetTokenBytes is the size of the random reset token (before hex encoding).
const resetTokenBytes = 32

// defaultEmailVerificationTokenTTL is used when SetEmailVerificationTokenTTL is
// never called or called with a non-positive value (P-019).
const defaultEmailVerificationTokenTTL = 24 * time.Hour

// verificationTokenBytes is the size of the random email-verification token
// (before hex encoding) — 256 bits, same strength as the reset token.
const verificationTokenBytes = 32

// RoleAssigner assigns the platform_admin role to a user. It is implemented by
// the rbac service and used to bootstrap the first registered user as a
// platform administrator (P-014).
type RoleAssigner interface {
	AssignPlatformAdmin(ctx context.Context, userID uuid.UUID) error
}

// SeededTemplate holds the ids created when a user picks an onboarding template
// (P-018 rework). It is a primitive mirror of onboarding.SeedResult; the main.go
// adapter translates, so the user module does not import onboarding.
type SeededTemplate struct {
	SolutionID   uuid.UUID
	CapabilityID uuid.UUID
	DatasetID    uuid.UUID
	FeatureSetID uuid.UUID
}

// OnboardingSeeder seeds one chosen sample template into a workspace (P-018
// rework). Wired in main over *onboarding.Seeder via a translating adapter so
// the user module does not import onboarding. Optional: when unset, choosing a
// template fails clearly rather than silently doing nothing.
type OnboardingSeeder interface {
	// KnownTemplate reports whether key names a real template, so the handler
	// can answer 422 for a bad key before attempting any (slow) seeding.
	KnownTemplate(key string) bool
	// SeedTemplate provisions the named template and returns the created ids.
	SeedTemplate(ctx context.Context, workspaceID, userID uuid.UUID, key string) (SeededTemplate, error)
}

// onboardingSeedTimeout bounds a synchronous template seed: ingesting a CSV and
// materializing a feature set is slow, but must never run unbounded.
const onboardingSeedTimeout = 2 * time.Minute

// Service implements user authentication: registration, password login, refresh
// rotation, logout, and profile retrieval.
type Service struct {
	repo           Repository
	tm             *auth.TokenManager
	assigner       RoleAssigner     // optional; set via SetRoleAssigner
	orgProvisioner OrgProvisioner   // set via SetOrgProvisioner; required for Register
	seeder         OnboardingSeeder // optional; set via SetOnboardingSeeder (P-018)

	mailer                    mailer.Sender // set via SetMailer; required for ForgotPassword to deliver a link
	frontendURL               string        // set via SetFrontendURL; used to build the reset link
	passwordResetTokenTTL     time.Duration // set via SetPasswordResetTokenTTL; defaults to defaultPasswordResetTokenTTL
	emailVerificationTokenTTL time.Duration // set via SetEmailVerificationTokenTTL; defaults to defaultEmailVerificationTokenTTL

	oidc OIDCClient // set via SetGoogleOIDC; nil disables social login (P-016)
}

// NewService builds a Service backed by the given repository and token manager.
func NewService(r Repository, tm *auth.TokenManager) *Service {
	return &Service{repo: r, tm: tm}
}

// SetRoleAssigner wires the RBAC bootstrap assigner. Optional; when set, the
// first registered user is granted platform_admin.
func (s *Service) SetRoleAssigner(a RoleAssigner) { s.assigner = a }

// SetOrgProvisioner wires the self-serve organization creation path (P-109).
// Required for Register: without it, registration fails clearly rather than
// silently skipping organization setup.
func (s *Service) SetOrgProvisioner(p OrgProvisioner) { s.orgProvisioner = p }

// SetOnboardingSeeder wires the onboarding sample seeder (P-018). Optional;
// when set, the user can choose a sample template to seed their workspace via
// ChooseTemplate (POST /me/onboarding/template).
func (s *Service) SetOnboardingSeeder(seed OnboardingSeeder) { s.seeder = seed }

// SetMailer wires the outbound-email sender used by ForgotPassword (P-017).
// Without it, ForgotPassword still returns its generic response (no
// enumeration) but no link is ever delivered.
func (s *Service) SetMailer(m mailer.Sender) { s.mailer = m }

// SetFrontendURL sets the base URL used to build the reset-password link
// (e.g. "https://app.example.com" → ".../reset-password?token=...").
func (s *Service) SetFrontendURL(u string) { s.frontendURL = strings.TrimRight(u, "/") }

// SetPasswordResetTokenTTL overrides the reset token lifetime.
// Non-positive values are ignored (defaultPasswordResetTokenTTL applies).
func (s *Service) SetPasswordResetTokenTTL(d time.Duration) {
	if d > 0 {
		s.passwordResetTokenTTL = d
	}
}

// SetEmailVerificationTokenTTL overrides the email-verification token lifetime
// (P-019). Non-positive values are ignored (defaultEmailVerificationTokenTTL
// applies).
func (s *Service) SetEmailVerificationTokenTTL(d time.Duration) {
	if d > 0 {
		s.emailVerificationTokenTTL = d
	}
}

// Register creates a new standard user account with an argon2id password
// hash, plus a new organization the user is scoped into as org_admin
// (self-serve registration, P-109). Every registration creates exactly one
// organization; there is no org-less registration path.
func (s *Service) Register(ctx context.Context, in RegisterInput) (*RegisterResult, error) {
	in.Email = strings.TrimSpace(strings.ToLower(in.Email))
	if !validEmail(in.Email) {
		return nil, domerr.New(domerr.CodeInvalidInput, "invalid email")
	}
	if len(in.Password) < minPasswordLength {
		return nil, domerr.New(domerr.CodeInvalidInput,
			fmt.Sprintf("password must be at least %d characters", minPasswordLength))
	}
	in.DisplayName = strings.TrimSpace(in.DisplayName)
	in.OrganizationName = strings.TrimSpace(in.OrganizationName)
	if in.OrganizationName == "" {
		return nil, domerr.New(domerr.CodeInvalidInput, "organization_name is required")
	}
	slug := strings.TrimSpace(in.OrganizationSlug)
	if slug == "" {
		slug = organization.Slugify(in.OrganizationName)
	}
	if err := organization.ValidateSlug(slug); err != nil {
		return nil, domerr.New(domerr.CodeInvalidInput, "organization_slug: "+err.Error())
	}
	if s.orgProvisioner == nil {
		return nil, domerr.New(domerr.CodeInternal, "self-serve registration is not configured")
	}

	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		return nil, domerr.New(domerr.CodeInternal, "failed to hash password")
	}
	u, org, ws, err := s.repo.CreateWithOrg(ctx, CreateUserInput{
		Email:        in.Email,
		DisplayName:  in.DisplayName,
		PasswordHash: hash,
		Type:         TypeStandard,
	}, in.OrganizationName, slug, s.orgProvisioner)
	if err != nil {
		return nil, err
	}
	s.bootstrapFirstUser(ctx, u.ID)
	// Onboarding sample data is no longer seeded here (P-018 rework): the user
	// picks a template on first login (POST /me/onboarding/template), so the
	// workspace starts empty until they choose one.
	// Send the verification link (P-019). Best-effort: the account and org are
	// already committed, so a token/send failure must not fail registration —
	// the user can request a fresh link via resend-verification.
	s.sendVerificationEmail(ctx, u)
	return &RegisterResult{User: u, Organization: org, Workspace: ws}, nil
}

// sendVerificationEmail generates a single-use verification token, persists its
// hash, and emails the raw link (P-019). Errors are swallowed (best-effort): a
// failure leaves the user unverified and able to resend. Only the raw token is
// ever emailed; only its SHA-256 hash is stored.
func (s *Service) sendVerificationEmail(ctx context.Context, u *User) {
	raw, err := randHex(verificationTokenBytes)
	if err != nil {
		return
	}
	ttl := s.emailVerificationTokenTTL
	if ttl <= 0 {
		ttl = defaultEmailVerificationTokenTTL
	}
	if _, err := s.repo.CreateEmailVerificationToken(ctx, CreateEmailVerificationTokenInput{
		UserID:    u.ID,
		TokenHash: hashResetToken(raw),
		ExpiresAt: time.Now().Add(ttl),
	}); err != nil {
		return
	}
	if s.mailer != nil {
		link := s.frontendURL + "/verify-email?token=" + raw
		body := fmt.Sprintf(
			"Welcome to Pradra Studio! Confirm your email to activate your account.\n\n"+
				"Verify your email: %s\n\nThis link expires in %s. If you did not create this account, ignore this email.",
			link, ttl.Round(time.Minute))
		_ = s.mailer.Send(ctx, u.Email, "Verify your Pradra Studio email", body)
	}
}

// VerifyEmail consumes a verification token and marks the user's email verified
// (P-019). A missing, already-used, or expired token all fail with the same
// generic error so a caller cannot distinguish the reason.
func (s *Service) VerifyEmail(ctx context.Context, token string) error {
	if strings.TrimSpace(token) == "" {
		return domerr.New(domerr.CodeUnauthorized, "invalid or expired verification token")
	}
	_, err := s.repo.VerifyEmail(ctx, hashResetToken(token))
	return err
}

// ResendVerification issues a fresh verification link for an unverified account
// (P-019). Like ForgotPassword, it never reveals whether the email exists or is
// already verified: an unknown email, an already-verified account, and a real
// resend all produce the same (no-op-visible) outcome. A malformed email is
// still rejected up front.
func (s *Service) ResendVerification(ctx context.Context, email string) error {
	email = strings.TrimSpace(strings.ToLower(email))
	if !validEmail(email) {
		return domerr.New(domerr.CodeInvalidInput, "invalid email")
	}
	u, err := s.repo.GetByEmail(ctx, email)
	if err != nil || u.EmailVerifiedAt != nil {
		// Unknown email or already verified → nothing to do, same response.
		return nil
	}
	s.sendVerificationEmail(ctx, u)
	return nil
}

// ChooseTemplate seeds the sample template named by key into workspaceID and
// records the created resource ids in the user's onboarding state (P-018
// rework), returning the merged state. It is idempotent: once a template is
// recorded, a repeat call returns the stored state without seeding again (so a
// double-clicked picker never creates duplicates). The seed runs synchronously
// behind the picker's progress dialog, bounded by onboardingSeedTimeout.
func (s *Service) ChooseTemplate(ctx context.Context, userID, workspaceID uuid.UUID, key string) (map[string]any, error) {
	if s.seeder == nil {
		return nil, domerr.New(domerr.CodeInternal, "onboarding seeding is not configured")
	}
	if workspaceID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "workspace_id is required")
	}
	if !s.seeder.KnownTemplate(key) {
		return nil, domerr.New(domerr.CodeInvalidInput, "unknown template: "+key)
	}
	state, err := s.GetOnboarding(ctx, userID)
	if err != nil {
		return nil, err
	}
	if _, ok := state["template"]; ok {
		// Already chosen — idempotent no-op.
		return state, nil
	}

	seedCtx, cancel := context.WithTimeout(ctx, onboardingSeedTimeout)
	defer cancel()
	res, err := s.seeder.SeedTemplate(seedCtx, workspaceID, userID, key)
	if err != nil {
		return nil, domerr.New(domerr.CodeInternal, "failed to set up the sample template")
	}

	patch := map[string]any{
		"template": map[string]any{
			"key":            key,
			"solution_id":    res.SolutionID.String(),
			"capability_id":  res.CapabilityID.String(),
			"dataset_id":     res.DatasetID.String(),
			"feature_set_id": res.FeatureSetID.String(),
		},
		"welcome_dismissed": true,
	}
	return s.UpdateOnboarding(ctx, userID, patch)
}

// GetOnboarding returns the user's onboarding state (P-018), an empty map when
// nothing has been set yet.
func (s *Service) GetOnboarding(ctx context.Context, userID uuid.UUID) (map[string]any, error) {
	raw, err := s.repo.GetOnboardingState(ctx, userID)
	if err != nil {
		return nil, err
	}
	m := map[string]any{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, domerr.New(domerr.CodeInternal, "corrupt onboarding state")
		}
	}
	return m, nil
}

// UpdateOnboarding merges patch into the user's stored onboarding state and
// returns the merged result. Top-level keys overwrite; the nested "steps" map is
// deep-merged so marking one step complete never clears the others.
func (s *Service) UpdateOnboarding(ctx context.Context, userID uuid.UUID, patch map[string]any) (map[string]any, error) {
	cur, err := s.GetOnboarding(ctx, userID)
	if err != nil {
		return nil, err
	}
	merged := mergeOnboarding(cur, patch)
	b, err := json.Marshal(merged)
	if err != nil {
		return nil, domerr.New(domerr.CodeInvalidInput, "invalid onboarding state")
	}
	if err := s.repo.SetOnboardingState(ctx, userID, b); err != nil {
		return nil, err
	}
	return merged, nil
}

// mergeOnboarding returns cur with patch applied: top-level keys are replaced,
// except "steps", whose sub-keys are merged into the existing steps map.
func mergeOnboarding(cur, patch map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range cur {
		out[k] = v
	}
	for k, v := range patch {
		if k == "steps" {
			out["steps"] = mergeSteps(out["steps"], v)
			continue
		}
		out[k] = v
	}
	return out
}

// mergeSteps deep-merges the steps sub-map. Non-map inputs are treated as empty.
func mergeSteps(cur, patch any) map[string]any {
	out := map[string]any{}
	if m, ok := cur.(map[string]any); ok {
		for k, v := range m {
			out[k] = v
		}
	}
	if m, ok := patch.(map[string]any); ok {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}

// bootstrapFirstUser grants platform_admin to the first registered user so the
// system has an initial administrator. Best-effort: assignment errors are
// ignored so registration still succeeds.
func (s *Service) bootstrapFirstUser(ctx context.Context, userID uuid.UUID) {
	if s.assigner == nil {
		return
	}
	if n, err := s.repo.Count(ctx); err == nil && n == 1 {
		_ = s.assigner.AssignPlatformAdmin(ctx, userID)
	}
}

// Login verifies credentials and issues an access/refresh token pair. A new
// refresh-token family is started on each login.
func (s *Service) Login(ctx context.Context, in LoginInput) (*TokenPair, error) {
	email := strings.TrimSpace(strings.ToLower(in.Email))
	u, err := s.repo.GetByEmail(ctx, email)
	if err != nil {
		if de := domerr.As(err); de != nil && de.Code == domerr.CodeNotFound {
			// Do not leak whether the email exists; return a generic 401.
			return nil, domerr.New(domerr.CodeUnauthorized, "invalid email or password")
		}
		// A real DB/infra error (timeout, connection reset) is not "wrong
		// password" — surface it as 500 so it's visible instead of masquerading
		// as a bogus credential rejection.
		return nil, domerr.Wrap(domerr.CodeInternal, "failed to look up user", err)
	}
	if u.Status != StatusActive {
		return nil, domerr.New(domerr.CodeUnauthorized, "account is not active")
	}
	if u.PasswordHash == "" {
		return nil, domerr.New(domerr.CodeUnauthorized, "invalid email or password")
	}
	if err := auth.ComparePassword(u.PasswordHash, in.Password); err != nil {
		return nil, domerr.New(domerr.CodeUnauthorized, "invalid email or password")
	}
	// Email-verification gate (P-019), checked only AFTER the password verifies
	// so an attacker without valid credentials cannot probe whether an account
	// is verified. A distinct code lets the FE offer "resend verification".
	if u.EmailVerifiedAt == nil {
		return nil, domerr.New(domerr.CodeEmailUnverified, "email not verified")
	}
	return s.issueTokens(ctx, u, auth.NewFamilyID())
}

// Refresh validates a refresh JWT, rotates it (old jti revoked, new one issued
// in the same family), and returns a new token pair. A revoked or unknown jti
// is treated as token theft: the whole family is revoked and the request is
// rejected.
func (s *Service) Refresh(ctx context.Context, refreshTok string) (*TokenPair, error) {
	claims, err := s.tm.Verify(refreshTok)
	if err != nil {
		return nil, domerr.New(domerr.CodeUnauthorized, "invalid refresh token")
	}
	if claims.TokenType != auth.TokenRefresh {
		return nil, domerr.New(domerr.CodeUnauthorized, "not a refresh token")
	}
	familyID, err := uuid.Parse(claims.FamilyID)
	if err != nil {
		return nil, domerr.New(domerr.CodeUnauthorized, "invalid refresh token")
	}

	rt, err := s.repo.GetRefreshToken(ctx, claims.JTI)
	if err != nil {
		// Unknown jti but valid signature → reuse/theft: revoke family.
		_ = s.repo.RevokeRefreshFamily(ctx, familyID)
		return nil, domerr.New(domerr.CodeUnauthorized, "refresh token reuse detected")
	}
	if rt.Status == RefreshRevoked {
		// Reuse of a rotated token → revoke the whole family.
		_ = s.repo.RevokeRefreshFamily(ctx, familyID)
		return nil, domerr.New(domerr.CodeUnauthorized, "refresh token reuse detected")
	}
	userID, err := uuid.Parse(claims.Subject)
	if err != nil || rt.UserID != userID {
		return nil, domerr.New(domerr.CodeUnauthorized, "invalid refresh token")
	}

	// Rotate: revoke the presented jti, issue a new one in the same family.
	if err := s.repo.RevokeRefreshToken(ctx, claims.JTI); err != nil {
		return nil, domerr.New(domerr.CodeInternal, "failed to rotate refresh token")
	}
	u, err := s.repo.GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	if u.Status != StatusActive {
		return nil, domerr.New(domerr.CodeUnauthorized, "account is not active")
	}
	return s.issueTokens(ctx, u, familyID.String())
}

// Logout revokes the presented refresh token (ending that session's ability to
// refresh). Access tokens are short-lived and simply expire.
func (s *Service) Logout(ctx context.Context, refreshTok string) error {
	claims, err := s.tm.Verify(refreshTok)
	if err != nil {
		return domerr.New(domerr.CodeUnauthorized, "invalid refresh token")
	}
	if claims.TokenType != auth.TokenRefresh {
		return domerr.New(domerr.CodeUnauthorized, "not a refresh token")
	}
	if err := s.repo.RevokeRefreshToken(ctx, claims.JTI); err != nil {
		return err
	}
	return nil
}

// Me returns the profile of the authenticated user.
func (s *Service) Me(ctx context.Context, userID uuid.UUID) (*User, error) {
	return s.repo.GetByID(ctx, userID)
}

// List returns a page of users across the platform (P-193 super-admin console).
// A caller reaches this only through the platform-scoped read:user gate.
func (s *Service) List(ctx context.Context, p ListParams) ([]*User, int, error) {
	if p.Status != "" && !p.Status.Valid() {
		return nil, 0, domerr.New(domerr.CodeInvalidInput, "invalid status filter")
	}
	return s.repo.List(ctx, p)
}

// CountByStatus returns the live user count grouped by status (overview card).
func (s *Service) CountByStatus(ctx context.Context) (map[Status]int, error) {
	return s.repo.CountByStatus(ctx)
}

// Suspend blocks a user (security/admin action). Deactivate takes the account
// offline. Both revoke every active refresh token so existing sessions cannot
// be extended once their short-lived access token expires.
func (s *Service) Suspend(ctx context.Context, id uuid.UUID) (*User, error) {
	return s.setStatus(ctx, id, StatusSuspended)
}

// Deactivate takes a user account offline (admin action).
func (s *Service) Deactivate(ctx context.Context, id uuid.UUID) (*User, error) {
	return s.setStatus(ctx, id, StatusDeactivated)
}

// Reactivate returns a suspended/deactivated user to active.
func (s *Service) Reactivate(ctx context.Context, id uuid.UUID) (*User, error) {
	return s.setStatus(ctx, id, StatusActive)
}

// setStatus enforces the legal transitions and, when moving a user out of
// active, revokes their active refresh tokens (login already rejects any
// non-active account, so suspension takes effect within the access-token TTL).
func (s *Service) setStatus(ctx context.Context, id uuid.UUID, target Status) (*User, error) {
	cur, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if cur.Status == target {
		return nil, domerr.New(domerr.CodeConflict,
			fmt.Sprintf("user is already %s", target))
	}
	switch target {
	case StatusActive:
		// reactivate: only from suspended/deactivated (already ensured != active)
	case StatusSuspended, StatusDeactivated:
		if cur.Status != StatusActive {
			return nil, domerr.New(domerr.CodeConflict,
				fmt.Sprintf("cannot %s a %s account", target, cur.Status))
		}
	default:
		return nil, domerr.New(domerr.CodeInvalidInput, "invalid target status")
	}

	u, err := s.repo.SetStatus(ctx, id, target)
	if err != nil {
		return nil, err
	}
	if target != StatusActive {
		// Best-effort: the status change is the authoritative block; a revoke
		// failure must not leave the account half-suspended, so surface it.
		if err := s.repo.RevokeActiveRefreshTokens(ctx, id); err != nil {
			return nil, domerr.Wrap(domerr.CodeInternal, "failed to revoke sessions", err)
		}
	}
	return u, nil
}

// ForgotPassword always succeeds from the caller's point of view (no user
// enumeration, docs/25): a malformed email is rejected, but an unknown or
// inactive account produces exactly the same outcome as a real one — a
// reset token is only generated and emailed when the account actually
// exists and is active.
func (s *Service) ForgotPassword(ctx context.Context, email string) error {
	email = strings.TrimSpace(strings.ToLower(email))
	if !validEmail(email) {
		return domerr.New(domerr.CodeInvalidInput, "invalid email")
	}

	u, err := s.repo.GetByEmail(ctx, email)
	if err != nil || u.Status != StatusActive {
		return nil
	}

	raw, err := randHex(resetTokenBytes)
	if err != nil {
		return domerr.New(domerr.CodeInternal, "failed to generate reset token")
	}
	ttl := s.passwordResetTokenTTL
	if ttl <= 0 {
		ttl = defaultPasswordResetTokenTTL
	}
	if _, err := s.repo.CreatePasswordResetToken(ctx, CreatePasswordResetTokenInput{
		UserID:    u.ID,
		TokenHash: hashResetToken(raw),
		ExpiresAt: time.Now().Add(ttl),
	}); err != nil {
		return domerr.New(domerr.CodeInternal, "failed to create reset token")
	}

	if s.mailer != nil {
		link := s.frontendURL + "/reset-password?token=" + raw
		body := fmt.Sprintf(
			"A password reset was requested for your Pradra Studio account.\n\n"+
				"Reset your password: %s\n\nThis link expires in %s. If you did not request this, ignore this email.",
			link, ttl.Round(time.Minute))
		// Best-effort: delivery failure must not change the response (would
		// leak account existence via a different status/timing) and must not
		// block the request; log-and-continue.
		_ = s.mailer.Send(ctx, u.Email, "Reset your Pradra Studio password", body)
	}
	return nil
}

// ResetPassword consumes a reset token and sets a new password. A missing,
// already-used, or expired token all fail with the same generic error so a
// caller cannot distinguish the reason. On success every refresh token the
// user holds is revoked (P-012 theft-detection mechanism, reused here to
// force re-login on every other session — a reset must end all sessions, not
// just change the password).
func (s *Service) ResetPassword(ctx context.Context, token, newPassword string) error {
	if len(newPassword) < minPasswordLength {
		return domerr.New(domerr.CodeInvalidInput,
			fmt.Sprintf("password must be at least %d characters", minPasswordLength))
	}
	if strings.TrimSpace(token) == "" {
		return domerr.New(domerr.CodeUnauthorized, "invalid or expired reset token")
	}
	hash, err := auth.HashPassword(newPassword)
	if err != nil {
		return domerr.New(domerr.CodeInternal, "failed to hash password")
	}
	_, err = s.repo.ResetPassword(ctx, hashResetToken(token), hash)
	return err
}

// issueTokens creates an access JWT and a persisted refresh JWT in the given
// family, updates last_login_at, and returns the pair.
func (s *Service) issueTokens(ctx context.Context, u *User, familyID string) (*TokenPair, error) {
	access, err := s.tm.IssueAccess(u.ID.String(), u.Email, string(u.Type))
	if err != nil {
		return nil, domerr.New(domerr.CodeInternal, "failed to issue access token")
	}

	jti := auth.NewJTI()
	famID, err := uuid.Parse(familyID)
	if err != nil {
		return nil, domerr.New(domerr.CodeInternal, "invalid family id")
	}
	expiresAt := time.Now().Add(s.tm.RefreshTTL())
	if err := s.repo.StoreRefreshToken(ctx, StoreRefreshInput{
		UserID:    u.ID,
		JTI:       jti,
		FamilyID:  famID,
		ExpiresAt: expiresAt,
	}); err != nil {
		return nil, err
	}
	refresh, err := s.tm.IssueRefresh(u.ID.String(), jti, familyID)
	if err != nil {
		return nil, domerr.New(domerr.CodeInternal, "failed to issue refresh token")
	}

	_ = s.repo.UpdateLastLogin(ctx, u.ID, time.Now())

	return &TokenPair{
		AccessToken:  access,
		RefreshToken: refresh,
		TokenType:    "Bearer",
		ExpiresIn:    int64(s.tm.AccessTTL().Seconds()),
		User:         u,
	}, nil
}

func validEmail(s string) bool {
	addr, err := mail.ParseAddress(s)
	return err == nil && strings.EqualFold(addr.Address, s)
}

// randHex returns n random bytes hex-encoded (2n hex characters).
func randHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func hashResetToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
