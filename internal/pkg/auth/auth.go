// Package auth provides authentication primitives for AIForge: HS256 JWT
// issuance/verification (access + refresh tokens) and argon2id password
// hashing. It has no database dependency so handlers and tests can compose it
// freely.
package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// TokenType identifies a token's purpose.
type TokenType string

const (
	TokenAccess  TokenType = "access"
	TokenRefresh TokenType = "refresh"
)

// Claims is the set of JWT claims AIForge tokens carry. Field names mirror the
// standard JWT claim short-names where applicable.
type Claims struct {
	Subject   string    `json:"sub"`            // user id
	Email     string    `json:"email"`          // user email (access only)
	UserType  string    `json:"type,omitempty"` // user type (access only)
	TokenType TokenType `json:"tt"`             // "access" | "refresh"
	JTI       string    `json:"jti,omitempty"`  // refresh token id
	FamilyID  string    `json:"fam,omitempty"`  // refresh token family
	IssuedAt  int64     `json:"iat"`            // unix seconds
	ExpiresAt int64     `json:"exp"`            // unix seconds
}

// TokenManager issues and verifies HS256 JWTs using a shared secret.
type TokenManager struct {
	secret     []byte
	accessTTL  time.Duration
	refreshTTL time.Duration
	issuer     string
}

// New builds a TokenManager. A short accessTTL and longer refreshTTL match the
// docs/25 guidance (access minutes, refresh days).
func New(secret string, accessTTL, refreshTTL time.Duration) *TokenManager {
	if accessTTL <= 0 {
		accessTTL = 15 * time.Minute
	}
	if refreshTTL <= 0 {
		refreshTTL = 7 * 24 * time.Hour
	}
	return &TokenManager{
		secret:     []byte(secret),
		accessTTL:  accessTTL,
		refreshTTL: refreshTTL,
		issuer:     "aiforge",
	}
}

// AccessTTL returns the configured access-token lifetime.
func (m *TokenManager) AccessTTL() time.Duration { return m.accessTTL }

// RefreshTTL returns the configured refresh-token lifetime.
func (m *TokenManager) RefreshTTL() time.Duration { return m.refreshTTL }

// IssueAccess creates a short-lived access JWT for the given user.
func (m *TokenManager) IssueAccess(userID, email, userType string) (string, error) {
	now := time.Now()
	c := Claims{
		Subject:   userID,
		Email:     email,
		UserType:  userType,
		TokenType: TokenAccess,
		IssuedAt:  now.Unix(),
		ExpiresAt: now.Add(m.accessTTL).Unix(),
	}
	return m.sign(c)
}

// IssueRefresh creates a longer-lived refresh JWT. jti and familyID identify the
// persisted refresh-token row used for rotation and revocation.
func (m *TokenManager) IssueRefresh(userID, jti, familyID string) (string, error) {
	now := time.Now()
	c := Claims{
		Subject:   userID,
		JTI:       jti,
		FamilyID:  familyID,
		TokenType: TokenRefresh,
		IssuedAt:  now.Unix(),
		ExpiresAt: now.Add(m.refreshTTL).Unix(),
	}
	return m.sign(c)
}

// Verify validates the signature and expiry of tok and returns its claims. It
// does NOT consult the refresh-token store; revocation is checked by the
// service layer for refresh tokens.
func (m *TokenManager) Verify(tok string) (*Claims, error) {
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		return nil, errors.New("auth: malformed token")
	}
	header, payload, sig := parts[0], parts[1], parts[2]

	mac := hmac.New(sha256.New, m.secret)
	mac.Write([]byte(header + "." + payload))
	expected := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(sig), []byte(expected)) {
		return nil, errors.New("auth: invalid signature")
	}

	var c Claims
	dec, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return nil, fmt.Errorf("auth: decode payload: %w", err)
	}
	if err := json.Unmarshal(dec, &c); err != nil {
		return nil, fmt.Errorf("auth: parse claims: %w", err)
	}
	if time.Now().Unix() >= c.ExpiresAt {
		return nil, errors.New("auth: token expired")
	}
	return &c, nil
}

// NewJTI returns a fresh random jti for a refresh token.
func NewJTI() string { return uuid.NewString() }

// NewFamilyID returns a fresh random family id for a refresh-token family.
func NewFamilyID() string { return uuid.NewString() }

type jwtHeader struct {
	Alg string `json:"alg"`
	Typ string `json:"typ"`
}

func (m *TokenManager) sign(c Claims) (string, error) {
	hdr, err := json.Marshal(jwtHeader{Alg: "HS256", Typ: "JWT"})
	if err != nil {
		return "", fmt.Errorf("auth: marshal header: %w", err)
	}
	payload, err := json.Marshal(c)
	if err != nil {
		return "", fmt.Errorf("auth: marshal claims: %w", err)
	}
	header := base64.RawURLEncoding.EncodeToString(hdr)
	body := base64.RawURLEncoding.EncodeToString(payload)

	mac := hmac.New(sha256.New, m.secret)
	mac.Write([]byte(header + "." + body))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return header + "." + body + "." + sig, nil
}
