package oauth

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Config carries the per-provider OAuth client credentials (P-016). The
// RedirectURL is a route of the SPA and must match the value registered with
// the provider verbatim — it is used identically in the authorize URL and the
// token exchange (anti open-redirect).
type Config struct {
	ClientID     string
	ClientSecret string
	RedirectURL  string
}

// Endpoints are the provider URLs. They default to Google's and are overridable
// in tests (a fake OIDC server via httptest) — deliberately not env vars.
type Endpoints struct {
	Auth    string
	Token   string
	JWKS    string
	Issuers []string
}

// GoogleEndpoints returns the production Google OAuth2/OIDC endpoints.
func GoogleEndpoints() Endpoints {
	return Endpoints{
		Auth:    "https://accounts.google.com/o/oauth2/v2/auth",
		Token:   "https://oauth2.googleapis.com/token",
		JWKS:    "https://www.googleapis.com/oauth2/v3/certs",
		Issuers: []string{"https://accounts.google.com", "accounts.google.com"},
	}
}

// Claims is the subset of the verified Google id_token this platform consumes.
type Claims struct {
	Sub           string
	Email         string
	EmailVerified bool
	Name          string
}

// GoogleClient performs the Authorization-Code + PKCE exchange and verifies the
// returned OIDC id_token against the provider's JWKS.
type GoogleClient struct {
	cfg  Config
	ep   Endpoints
	http *http.Client
	jwks *jwksCache
}

// NewGoogleClient builds a client with the production Google endpoints.
func NewGoogleClient(cfg Config) *GoogleClient {
	return NewGoogleClientWithEndpoints(cfg, GoogleEndpoints())
}

// NewGoogleClientWithEndpoints builds a client with explicit endpoints (tests
// point these at an httptest server).
func NewGoogleClientWithEndpoints(cfg Config, ep Endpoints) *GoogleClient {
	hc := &http.Client{Timeout: 10 * time.Second}
	return &GoogleClient{cfg: cfg, ep: ep, http: hc, jwks: newJWKSCache(ep.JWKS, hc)}
}

// AuthorizeURL builds the provider authorize URL for the SPA to redirect to.
func (c *GoogleClient) AuthorizeURL(state, nonce, challenge string) string {
	q := url.Values{}
	q.Set("client_id", c.cfg.ClientID)
	q.Set("redirect_uri", c.cfg.RedirectURL)
	q.Set("response_type", "code")
	q.Set("scope", "openid email profile")
	q.Set("state", state)
	q.Set("nonce", nonce)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	return c.ep.Auth + "?" + q.Encode()
}

// Exchange swaps an authorization code (+ PKCE verifier) for the raw id_token.
// The access/refresh tokens Google returns are discarded — the platform only
// needs the identity assertion once.
func (c *GoogleClient) Exchange(ctx context.Context, code, verifier string) (string, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("code_verifier", verifier)
	form.Set("client_id", c.cfg.ClientID)
	form.Set("client_secret", c.cfg.ClientSecret)
	form.Set("redirect_uri", c.cfg.RedirectURL)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.ep.Token,
		strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("token exchange: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("token exchange: status %d", resp.StatusCode)
	}
	var tr struct {
		IDToken string `json:"id_token"`
	}
	if err := json.Unmarshal(body, &tr); err != nil {
		return "", fmt.Errorf("parse token response: %w", err)
	}
	if tr.IDToken == "" {
		return "", fmt.Errorf("token response missing id_token")
	}
	return tr.IDToken, nil
}

// jwtHeader / jwtPayload are the fields we read from the id_token.
type jwtHeader struct {
	Alg string `json:"alg"`
	Kid string `json:"kid"`
}

type jwtPayload struct {
	Iss           string `json:"iss"`
	Aud           string `json:"aud"`
	Sub           string `json:"sub"`
	Exp           int64  `json:"exp"`
	Nonce         string `json:"nonce"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	Name          string `json:"name"`
}

// VerifyIDToken checks the id_token signature (RS256 via JWKS), issuer,
// audience (== client_id), expiry, and nonce, and returns the extracted claims.
// Any failure is a plain error; the caller maps every failure to a single
// generic 401 (D9) so which check failed is never leaked.
func (c *GoogleClient) VerifyIDToken(ctx context.Context, raw, expectedNonce string) (Claims, error) {
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return Claims{}, fmt.Errorf("malformed id_token")
	}
	headerJSON, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return Claims{}, fmt.Errorf("decode header: %w", err)
	}
	var hdr jwtHeader
	if err := json.Unmarshal(headerJSON, &hdr); err != nil {
		return Claims{}, fmt.Errorf("parse header: %w", err)
	}
	if hdr.Alg != "RS256" {
		return Claims{}, fmt.Errorf("unexpected alg %q", hdr.Alg)
	}

	pub, err := c.jwks.key(ctx, hdr.Kid)
	if err != nil {
		return Claims{}, err
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return Claims{}, fmt.Errorf("decode signature: %w", err)
	}
	signed := parts[0] + "." + parts[1]
	sum := sha256.Sum256([]byte(signed))
	if err := rsa.VerifyPKCS1v15(pub, crypto.SHA256, sum[:], sig); err != nil {
		return Claims{}, fmt.Errorf("signature verification failed")
	}

	payloadJSON, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Claims{}, fmt.Errorf("decode payload: %w", err)
	}
	var p jwtPayload
	if err := json.Unmarshal(payloadJSON, &p); err != nil {
		return Claims{}, fmt.Errorf("parse payload: %w", err)
	}
	if !c.validIssuer(p.Iss) {
		return Claims{}, fmt.Errorf("invalid issuer %q", p.Iss)
	}
	if p.Aud != c.cfg.ClientID {
		return Claims{}, fmt.Errorf("invalid audience")
	}
	if p.Exp <= time.Now().Unix() {
		return Claims{}, fmt.Errorf("id_token expired")
	}
	if p.Nonce == "" || p.Nonce != expectedNonce {
		return Claims{}, fmt.Errorf("nonce mismatch")
	}
	return Claims{
		Sub:           p.Sub,
		Email:         p.Email,
		EmailVerified: p.EmailVerified,
		Name:          p.Name,
	}, nil
}

func (c *GoogleClient) validIssuer(iss string) bool {
	for _, allowed := range c.ep.Issuers {
		if iss == allowed {
			return true
		}
	}
	return false
}
