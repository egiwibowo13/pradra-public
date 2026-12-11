package user

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/organization"
	"github.com/aiforge/aiforge/internal/pkg/auth"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
	"github.com/aiforge/aiforge/internal/pkg/oauth"
)

// oauthStateTTL bounds how long a started Google login may sit before its state
// row is unusable (D2).
const oauthStateTTL = 10 * time.Minute

// OIDCClient is the provider seam the social-login service depends on. It is
// satisfied by *oauth.GoogleClient in production and by a fake in tests, so the
// service is exercised without any HTTP or real Google.
type OIDCClient interface {
	AuthorizeURL(state, nonce, challenge string) string
	Exchange(ctx context.Context, code, verifier string) (string, error)
	VerifyIDToken(ctx context.Context, raw, nonce string) (oauth.Claims, error)
}

// errGoogleSignIn is the single generic failure returned for every verification
// failure (bad state/exchange/signature/iss/aud/exp/nonce, unverified email) so
// the caller can never tell which check failed (D9).
var errGoogleSignIn = domerr.New(domerr.CodeUnauthorized, "google sign-in failed")

// errAccountNotActive mirrors Login's message for a non-active account.
var errAccountNotActive = domerr.New(domerr.CodeUnauthorized, "account is not active")

// errSocialDisabled is returned when social login is off; the HTTP layer maps
// it to 404 so a disabled provider is indistinguishable from a nonexistent
// route (D6).
var errSocialDisabled = domerr.New(domerr.CodeNotFound, "social login is not enabled")

// SetGoogleOIDC wires the Google OIDC client, enabling the social-login routes.
// When never called (toggle off), StartGoogle/CompleteGoogle refuse with a
// 404-mapped error and the FE hides the button.
func (s *Service) SetGoogleOIDC(c OIDCClient) { s.oidc = c }

// GoogleEnabled reports whether social login with Google is configured.
func (s *Service) GoogleEnabled() bool { return s.oidc != nil }

// StartGoogle mints server-side state + nonce + PKCE verifier, persists the
// single-use state row, and returns the provider authorize URL for the SPA to
// redirect to.
func (s *Service) StartGoogle(ctx context.Context) (*GoogleStartResult, error) {
	if s.oidc == nil {
		return nil, errSocialDisabled
	}
	// Opportunistic cleanup of expired rows (D2) — best effort.
	_ = s.repo.SweepLoginStates(ctx)

	state, err := randHex(32)
	if err != nil {
		return nil, domerr.New(domerr.CodeInternal, "failed to generate state")
	}
	nonce, err := randHex(32)
	if err != nil {
		return nil, domerr.New(domerr.CodeInternal, "failed to generate nonce")
	}
	verifier, err := oauth.NewVerifier()
	if err != nil {
		return nil, domerr.New(domerr.CodeInternal, "failed to generate verifier")
	}
	challenge := oauth.ChallengeS256(verifier)
	authorizeURL := s.oidc.AuthorizeURL(state, nonce, challenge)

	if err := s.repo.CreateLoginState(ctx, LoginState{
		State:     state,
		Provider:  string(ProviderGoogle),
		Nonce:     nonce,
		Verifier:  verifier,
		ExpiresAt: time.Now().Add(oauthStateTTL),
	}); err != nil {
		return nil, domerr.New(domerr.CodeInternal, "failed to start sign-in")
	}
	return &GoogleStartResult{AuthorizeURL: authorizeURL, State: state}, nil
}

// CompleteGoogle consumes the state, exchanges the code, verifies the id_token,
// and resolves the identity to a token pair identical to password login.
func (s *Service) CompleteGoogle(ctx context.Context, code, state string) (*TokenPair, error) {
	if s.oidc == nil {
		return nil, errSocialDisabled
	}
	st, err := s.repo.ConsumeLoginState(ctx, state)
	if err != nil {
		return nil, errGoogleSignIn
	}
	idTok, err := s.oidc.Exchange(ctx, code, st.Verifier)
	if err != nil {
		return nil, errGoogleSignIn
	}
	cl, err := s.oidc.VerifyIDToken(ctx, idTok, st.Nonce)
	if err != nil {
		return nil, errGoogleSignIn
	}
	if !cl.EmailVerified || strings.TrimSpace(cl.Sub) == "" || strings.TrimSpace(cl.Email) == "" {
		return nil, errGoogleSignIn
	}
	email := strings.ToLower(strings.TrimSpace(cl.Email))
	return s.resolveGoogleUser(ctx, cl, email, false)
}

// resolveGoogleUser maps a verified identity to a user: existing identity →
// login; matching email → link; otherwise sign up. reentry guards the
// single re-resolution allowed after a concurrent-callback race.
func (s *Service) resolveGoogleUser(ctx context.Context, cl oauth.Claims, email string, reentry bool) (*TokenPair, error) {
	// 1. Known identity → login.
	if ident, err := s.repo.GetIdentity(ctx, ProviderGoogle, cl.Sub); err == nil {
		u, err := s.repo.GetByID(ctx, ident.UserID)
		if err != nil {
			return nil, errGoogleSignIn
		}
		if u.Status != StatusActive {
			return nil, errAccountNotActive
		}
		if ident.Email != email {
			_ = s.repo.UpdateIdentityEmail(ctx, ident.ID, email) // best-effort
		}
		return s.issueTokens(ctx, u, auth.NewFamilyID())
	}

	// 2. Existing user with the same (verified) email → link the identity.
	if u, err := s.repo.GetByEmail(ctx, email); err == nil {
		if u.Status != StatusActive {
			return nil, errAccountNotActive
		}
		if _, err := s.repo.CreateIdentity(ctx, u.ID, ProviderGoogle, cl.Sub, email); err != nil {
			if isConflict(err) && !reentry {
				// Two callbacks raced; the loser re-resolves (now the identity
				// row exists) → login path. One retry only.
				return s.resolveGoogleUser(ctx, cl, email, true)
			}
			return nil, errGoogleSignIn
		}
		// Linking a provider-verified email proves ownership: verify the account
		// if it was still pending (P-019). Best-effort — never block sign-in.
		if u.EmailVerifiedAt == nil {
			_ = s.repo.MarkEmailVerified(ctx, u.ID)
		}
		return s.issueTokens(ctx, u, auth.NewFamilyID())
	}

	// 3. Sign up a new password-less user + org.
	return s.signUpGoogle(ctx, cl, email, reentry)
}

// signUpGoogle provisions a new user with an org/workspace via the same
// self-serve path as password registration (D5). Org name derives from the
// Google display name (fallback: email local-part). Slug conflicts retry with a
// random suffix; an email/identity conflict means a concurrent sign-up won the
// race, so we re-resolve once into the login/link path.
func (s *Service) signUpGoogle(ctx context.Context, cl oauth.Claims, email string, reentry bool) (*TokenPair, error) {
	if s.orgProvisioner == nil {
		return nil, domerr.New(domerr.CodeInternal, "self-serve registration is not configured")
	}
	orgName := firstNonEmpty(strings.TrimSpace(cl.Name), localPart(email))

	for attempt := 0; attempt < 3; attempt++ {
		slug := googleOrgSlug(orgName, attempt)
		if slug == "" {
			return nil, domerr.New(domerr.CodeInternal, "failed to derive organization slug")
		}
		u, _, _, err := s.repo.CreateUserWithIdentityAndOrg(ctx, CreateUserInput{
			Email:        email,
			DisplayName:  cl.Name,
			PasswordHash: "",
			Type:         TypeStandard,
		}, IdentityInput{Provider: ProviderGoogle, Subject: cl.Sub, Email: email}, orgName, slug, s.orgProvisioner)
		if err == nil {
			s.bootstrapFirstUser(ctx, u.ID)
			return s.issueTokens(ctx, u, auth.NewFamilyID())
		}
		if isSlugConflict(err) {
			continue // retry with a fresh suffix
		}
		if isConflict(err) && !reentry {
			// email/identity race: a concurrent flow created the user first.
			return s.resolveGoogleUser(ctx, cl, email, true)
		}
		return nil, errGoogleSignIn
	}
	return nil, domerr.New(domerr.CodeConflict, "could not allocate a unique organization slug")
}

// ListIdentities returns the authenticated user's linked provider identities.
func (s *Service) ListIdentities(ctx context.Context, userID uuid.UUID) ([]*Identity, error) {
	return s.repo.ListIdentitiesByUser(ctx, userID)
}

// UnlinkIdentity removes a linked provider, refusing (409) when it is the user's
// last remaining login method (no password and only one identity) — anti-lockout
// (D8).
func (s *Service) UnlinkIdentity(ctx context.Context, userID uuid.UUID, provider IdentityProvider) error {
	u, err := s.repo.GetByID(ctx, userID)
	if err != nil {
		return err
	}
	if u.PasswordHash == "" {
		n, err := s.repo.CountIdentitiesByUser(ctx, userID)
		if err != nil {
			return err
		}
		if n <= 1 {
			return domerr.New(domerr.CodeConflict, "cannot unlink the last login method")
		}
	}
	return s.repo.SoftDeleteIdentity(ctx, userID, provider)
}

// --- helpers ----------------------------------------------------------------

func isConflict(err error) bool {
	de := domerr.As(err)
	return de != nil && de.Code == domerr.CodeConflict
}

func isSlugConflict(err error) bool {
	de := domerr.As(err)
	return de != nil && de.Code == domerr.CodeConflict && strings.Contains(de.Message, "slug")
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func localPart(email string) string {
	if i := strings.IndexByte(email, '@'); i > 0 {
		return email[:i]
	}
	return email
}

// googleOrgSlug slugifies orgName; on the first attempt the plain slug, on
// later attempts a random 4-hex suffix to dodge a slug collision.
func googleOrgSlug(orgName string, attempt int) string {
	base := organization.Slugify(orgName)
	if base == "" {
		base = "workspace"
	}
	if attempt == 0 {
		if organization.ValidateSlug(base) == nil {
			return base
		}
	}
	suffix, err := randHex(2) // 4 hex chars
	if err != nil {
		return ""
	}
	// Keep the base short enough that base-XXXX stays within the 64-char limit.
	if len(base) > 58 {
		base = strings.TrimRight(base[:58], "-")
	}
	candidate := base + "-" + suffix
	if organization.ValidateSlug(candidate) != nil {
		return ""
	}
	return candidate
}
