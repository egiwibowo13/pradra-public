// Package user implements user accounts and authentication (P-012): argon2id
// password login, JWT access/refresh tokens with refresh rotation and
// revocation, and the /me profile endpoint. RBAC enforcement is P-014; API
// tokens are P-013.
//
// See docs/20-user-management.md, docs/25-security.md, and
// plans/P-012-user-accounts-and-login.md.
package user

import (
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/organization"
	"github.com/aiforge/aiforge/internal/modules/workspace"
)

// Type is the account type of a user (docs/20).
type Type string

const (
	TypeStandard Type = "standard"
	TypeService  Type = "service"
	TypeAdmin    Type = "admin"
)

// Status is the account status of a user (docs/20).
type Status string

const (
	StatusActive      Status = "active"
	StatusSuspended   Status = "suspended"
	StatusDeactivated Status = "deactivated"
)

// User is a platform identity. PasswordHash is never serialized to JSON.
type User struct {
	ID              uuid.UUID  `json:"id"`
	Email           string     `json:"email"`
	DisplayName     string     `json:"display_name"`
	Type            Type       `json:"type"`
	Status          Status     `json:"status"`
	PasswordHash    string     `json:"-"`
	EmailVerifiedAt *time.Time `json:"email_verified_at,omitempty"`
	LastLoginAt     *time.Time `json:"last_login_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// RefreshToken is a persisted refresh-token row used for rotation/revocation.
type RefreshToken struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	JTI       string
	FamilyID  uuid.UUID
	Status    RefreshStatus
	ExpiresAt time.Time
	CreatedAt time.Time
}

// RefreshStatus is the lifecycle state of a persisted refresh token.
type RefreshStatus string

const (
	RefreshActive  RefreshStatus = "active"
	RefreshRevoked RefreshStatus = "revoked"
)

// CreateUserInput is the validated input for creating a user account.
type CreateUserInput struct {
	Email        string
	DisplayName  string
	PasswordHash string
	Type         Type
}

// Valid reports whether s is a recognized account status.
func (s Status) Valid() bool {
	switch s {
	case StatusActive, StatusSuspended, StatusDeactivated:
		return true
	}
	return false
}

// ListParams controls pagination and optional filtering of the platform-wide
// user listing (P-193, super-admin console). Query filters email/display_name
// substring; OrgID (when set) restricts to users holding any role in that org.
type ListParams struct {
	Page     int
	PageSize int
	Status   Status
	Type     Type
	Query    string
	OrgID    *uuid.UUID
}

// Normalize clamps pagination to sane bounds.
func (p *ListParams) Normalize() {
	if p.Page < 1 {
		p.Page = 1
	}
	if p.PageSize < 1 {
		p.PageSize = 20
	}
	if p.PageSize > 100 {
		p.PageSize = 100
	}
}

// Offset is the SQL OFFSET for the current page.
func (p ListParams) Offset() int { return (p.Page - 1) * p.PageSize }

// RegisterInput is the public input for self-registration. Registration is
// always self-serve org creation (P-109): OrganizationName is required,
// OrganizationSlug is optional (auto-slugified from the name when empty).
type RegisterInput struct {
	Email            string
	Password         string
	DisplayName      string
	OrganizationName string
	OrganizationSlug string
}

// RegisterResult is the outcome of self-serve registration (P-109): the new
// user, the organization created for them (in which they hold org_admin),
// and a default workspace created inside it so they land with somewhere to
// work immediately instead of an empty org.
type RegisterResult struct {
	User         *User
	Organization *organization.Organization
	Workspace    *workspace.Workspace
}

// LoginInput is the credential input for password login.
type LoginInput struct {
	Email    string
	Password string
}

// TokenPair is the response returned by login and refresh.
type TokenPair struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"` // "Bearer"
	ExpiresIn    int64  `json:"expires_in"` // access-token seconds
	User         *User  `json:"user"`
}

// StoreRefreshInput is the input for persisting a refresh token.
type StoreRefreshInput struct {
	UserID    uuid.UUID
	JTI       string
	FamilyID  uuid.UUID
	ExpiresAt time.Time
}

// PasswordResetToken is a persisted, single-use password reset token (P-017).
// Only the SHA-256 hash of the raw token is stored — same principle as API
// tokens (P-013) — so a database read never reveals a usable token.
type PasswordResetToken struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	TokenHash string
	ExpiresAt time.Time
	UsedAt    *time.Time
	CreatedAt time.Time
}

// CreatePasswordResetTokenInput is the input for persisting a new reset token.
type CreatePasswordResetTokenInput struct {
	UserID    uuid.UUID
	TokenHash string
	ExpiresAt time.Time
}

// EmailVerificationToken is a persisted, single-use email-verification token
// (P-019). Only the SHA-256 hash of the raw token is stored — same principle as
// password reset tokens — so a database read never reveals a usable token.
type EmailVerificationToken struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	TokenHash string
	ExpiresAt time.Time
	UsedAt    *time.Time
	CreatedAt time.Time
}

// CreateEmailVerificationTokenInput is the input for persisting a new
// verification token.
type CreateEmailVerificationTokenInput struct {
	UserID    uuid.UUID
	TokenHash string
	ExpiresAt time.Time
}

// --- Social login (P-016) ---------------------------------------------------

// IdentityProvider is an external identity provider a user can sign in with.
// Only Google ships in P-016; the model is generic so GitHub/Microsoft can
// follow without a schema change (out of scope here).
type IdentityProvider string

const (
	ProviderGoogle IdentityProvider = "google"
)

// Identity links an external provider account (keyed by the provider's stable
// subject id) to a platform user. Email is stored for display/audit only and
// refreshed on login when it changes — the link key is (provider, subject),
// never the email (D4).
type Identity struct {
	ID              uuid.UUID        `json:"-"`
	UserID          uuid.UUID        `json:"-"`
	Provider        IdentityProvider `json:"provider"`
	ProviderSubject string           `json:"-"`
	Email           string           `json:"email"`
	CreatedAt       time.Time        `json:"created_at"`
	UpdatedAt       time.Time        `json:"updated_at"`
}

// IdentityInput carries the provider identity resolved from a verified
// id_token, used when creating a new identity row.
type IdentityInput struct {
	Provider IdentityProvider
	Subject  string
	Email    string
}

// LoginState is a single-use, server-side OAuth state row (CSRF + PKCE + nonce),
// consumed exactly once at callback (D2).
type LoginState struct {
	State     string
	Provider  string
	Nonce     string
	Verifier  string
	ExpiresAt time.Time
}

// GoogleStartResult is returned by StartGoogle: the provider authorize URL the
// SPA redirects to, plus the state it must echo back on callback.
type GoogleStartResult struct {
	AuthorizeURL string `json:"authorize_url"`
	State        string `json:"state"`
}
