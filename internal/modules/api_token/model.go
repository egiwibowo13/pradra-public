// Package api_token implements personal/service API tokens (P-013): issuing,
// listing (masked), revoking, and authenticating bearer API tokens. The raw
// token secret is shown once at creation and stored only as a SHA-256 hash.
//
// See docs/20-user-management.md, docs/25-security.md, and
// plans/P-013-api-tokens.md.
package api_token

import (
	"time"

	"github.com/google/uuid"
)

// Status is the lifecycle state of an API token.
type Status string

const (
	StatusActive  Status = "active"
	StatusRevoked Status = "revoked"
	StatusExpired Status = "expired"
)

// Scope is a coarse-grained token capability. Fine-grained scopes are post-MVP.
type Scope string

const (
	ScopeRead  Scope = "read"
	ScopeWrite Scope = "write"
)

// APIToken is a persisted API token. The secret is never stored; only the
// SHA-256 hash and a non-secret display prefix are kept.
type APIToken struct {
	ID         uuid.UUID  `json:"id"`
	UserID     uuid.UUID  `json:"user_id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"` // non-secret display prefix, e.g. "aif_ab12cd34"
	Scopes     []Scope    `json:"scopes"`
	Status     Status     `json:"status"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
}

// CreateInput is the validated input for issuing a token.
type CreateInput struct {
	UserID    uuid.UUID
	Name      string
	Scopes    []Scope
	ExpiresAt *time.Time
}

// IssueResult is returned once at creation. Plaintext is the full token string
// the caller must store; it is never retrievable again.
type IssueResult struct {
	Plaintext string    `json:"plaintext"`
	Token     *APIToken `json:"token"`
}
