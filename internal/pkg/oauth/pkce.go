// Package oauth implements the minimal OAuth2 Authorization-Code + PKCE + OIDC
// verification the platform needs for social login (P-016), stdlib-only and
// hand-rolled to match the repo posture (JWT HS256 is hand-rolled too; SDKs are
// zero-dep). It deliberately does NOT depend on golang.org/x/oauth2 or
// coreos/go-oidc. Google is the only provider today; the shapes are generic.
package oauth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
)

// NewVerifier returns a PKCE code_verifier: 64 hex characters (from 32 random
// bytes). Hex is a subset of the RFC 7636 unreserved verifier charset
// [A-Za-z0-9-._~] and the length (64) is within the required 43–128.
func NewVerifier() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("pkce verifier: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// ChallengeS256 returns the S256 code_challenge for a verifier:
// base64url(sha256(verifier)) with no padding (RFC 7636 §4.2).
func ChallengeS256(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}
