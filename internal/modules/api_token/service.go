package api_token

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// tokenPrefixLen is the number of random hex chars in the display prefix.
const tokenPrefixLen = 8

// tokenSecretLen is the number of random hex chars in the secret half.
const tokenSecretLen = 32

// TokenBrand prefixes every AIForge API token so it is distinguishable and
// searchable (docs/25 note: "aif_<prefix>.<secret>").
const TokenBrand = "aif_"

// Service issues, lists, revokes, and authenticates API tokens.
type Service struct {
	repo Repository
}

// NewService builds a Service backed by the given repository.
func NewService(r Repository) *Service {
	return &Service{repo: r}
}

// Issue creates a new API token for the user. The plaintext token is returned
// exactly once; only its SHA-256 hash and display prefix are persisted.
func (s *Service) Issue(ctx context.Context, in CreateInput) (*IssueResult, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return nil, domerr.New(domerr.CodeInvalidInput, "name is required")
	}
	if in.UserID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "user_id is required")
	}
	if err := validateScopes(in.Scopes); err != nil {
		return nil, err
	}
	if in.ExpiresAt != nil && !in.ExpiresAt.After(time.Now()) {
		return nil, domerr.New(domerr.CodeInvalidInput, "expires_at must be in the future")
	}

	prefix, _, plaintext, err := generateToken()
	if err != nil {
		return nil, domerr.New(domerr.CodeInternal, "failed to generate token")
	}
	hash := hashToken(plaintext)

	t, err := s.repo.Create(ctx, createInput{
		UserID:    in.UserID,
		Name:      in.Name,
		Hash:      hash,
		Prefix:    prefix,
		Scopes:    in.Scopes,
		ExpiresAt: in.ExpiresAt,
	})
	if err != nil {
		return nil, err
	}
	return &IssueResult{Plaintext: plaintext, Token: t}, nil
}

// List returns the caller's tokens (masked — no secret/hash is exposed).
func (s *Service) List(ctx context.Context, userID uuid.UUID) ([]*APIToken, error) {
	if userID == (uuid.UUID{}) {
		return nil, domerr.New(domerr.CodeInvalidInput, "user_id is required")
	}
	return s.repo.ListByUser(ctx, userID)
}

// Revoke marks one of the caller's tokens revoked.
func (s *Service) Revoke(ctx context.Context, id, userID uuid.UUID) error {
	if id == (uuid.UUID{}) || userID == (uuid.UUID{}) {
		return domerr.New(domerr.CodeInvalidInput, "id and user_id are required")
	}
	return s.repo.Revoke(ctx, id, userID)
}

// Authenticate validates a raw bearer token, updates last_used_at, and returns
// the owning user id and scopes. A revoked or expired token is rejected.
func (s *Service) Authenticate(ctx context.Context, raw string) (userID uuid.UUID, scopes []Scope, err error) {
	if !strings.HasPrefix(raw, TokenBrand) {
		return uuid.Nil, nil, domerr.New(domerr.CodeUnauthorized, "invalid token")
	}
	t, err := s.repo.GetByHash(ctx, hashToken(raw))
	if err != nil {
		return uuid.Nil, nil, domerr.New(domerr.CodeUnauthorized, "invalid token")
	}
	if t.Status == StatusRevoked {
		return uuid.Nil, nil, domerr.New(domerr.CodeUnauthorized, "token revoked")
	}
	if t.ExpiresAt != nil && !t.ExpiresAt.After(time.Now()) {
		return uuid.Nil, nil, domerr.New(domerr.CodeUnauthorized, "token expired")
	}
	_ = s.repo.UpdateLastUsed(ctx, t.ID, time.Now())
	return t.UserID, t.Scopes, nil
}

func validateScopes(scopes []Scope) error {
	seen := map[Scope]bool{}
	for _, sc := range scopes {
		switch sc {
		case ScopeRead, ScopeWrite:
		default:
			return domerr.New(domerr.CodeInvalidInput,
				fmt.Sprintf("invalid scope %q (allowed: read, write)", sc))
		}
		if seen[sc] {
			return domerr.New(domerr.CodeInvalidInput,
				fmt.Sprintf("duplicate scope %q", sc))
		}
		seen[sc] = true
	}
	return nil
}

// generateToken returns (prefix, secret, plaintext). plaintext = prefix + "." + secret.
func generateToken() (prefix, secret, plaintext string, err error) {
	p, err := randHex(tokenPrefixLen)
	if err != nil {
		return "", "", "", err
	}
	prefix = TokenBrand + p
	s, err := randHex(tokenSecretLen)
	if err != nil {
		return "", "", "", err
	}
	secret = s
	plaintext = prefix + "." + secret
	return prefix, secret, plaintext, nil
}

func randHex(n int) (string, error) {
	b := make([]byte, (n+1)/2)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b)[:n], nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
