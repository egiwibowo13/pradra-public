package oauth

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const testClientID = "test-client-id.apps.googleusercontent.com"

// fakeGoogle is a stand-in OIDC provider: it serves a JWKS built from a
// generated RSA key and a /token endpoint that returns a pre-set id_token.
type fakeGoogle struct {
	srv       *httptest.Server
	key       *rsa.PrivateKey
	kid       string
	idToken   string // returned by /token
	jwksHits  int32
	tokenCode string // expected code on /token (optional)
}

func newFakeGoogle(t *testing.T) *fakeGoogle {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("gen key: %v", err)
	}
	fg := &fakeGoogle{key: key, kid: "kid-1"}
	mux := http.NewServeMux()
	mux.HandleFunc("/certs", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&fg.jwksHits, 1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(jwksDoc{Keys: []jwk{fg.jwk()}})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"id_token": fg.idToken})
	})
	fg.srv = httptest.NewServer(mux)
	t.Cleanup(fg.srv.Close)
	return fg
}

func (fg *fakeGoogle) jwk() jwk {
	pub := fg.key.PublicKey
	return jwk{
		Kid: fg.kid,
		Kty: "RSA",
		N:   base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
		E:   base64.RawURLEncoding.EncodeToString(bigIntExponent(pub.E)),
	}
}

func bigIntExponent(e int) []byte {
	// Standard exponent 65537 → 0x010001.
	b := []byte{byte(e >> 16), byte(e >> 8), byte(e)}
	for len(b) > 1 && b[0] == 0 {
		b = b[1:]
	}
	return b
}

func (fg *fakeGoogle) endpoints() Endpoints {
	return Endpoints{
		Auth:    fg.srv.URL + "/auth",
		Token:   fg.srv.URL + "/token",
		JWKS:    fg.srv.URL + "/certs",
		Issuers: []string{"https://accounts.google.com"},
	}
}

func (fg *fakeGoogle) client() *GoogleClient {
	return NewGoogleClientWithEndpoints(Config{
		ClientID:     testClientID,
		ClientSecret: "secret",
		RedirectURL:  "http://localhost:5173/auth/google/callback",
	}, fg.endpoints())
}

// signToken builds and RS256-signs a JWT with the given payload and kid.
func (fg *fakeGoogle) signToken(t *testing.T, kid string, payload jwtPayload) string {
	t.Helper()
	return signWith(t, fg.key, kid, payload)
}

func signWith(t *testing.T, key *rsa.PrivateKey, kid string, payload jwtPayload) string {
	t.Helper()
	hdr, _ := json.Marshal(jwtHeader{Alg: "RS256", Kid: kid})
	body, _ := json.Marshal(payload)
	seg := base64.RawURLEncoding.EncodeToString(hdr) + "." +
		base64.RawURLEncoding.EncodeToString(body)
	sum := sha256.Sum256([]byte(seg))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	return seg + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func validPayload() jwtPayload {
	return jwtPayload{
		Iss:           "https://accounts.google.com",
		Aud:           testClientID,
		Sub:           "google-sub-123",
		Exp:           time.Now().Add(time.Hour).Unix(),
		Nonce:         "nonce-abc",
		Email:         "user@example.com",
		EmailVerified: true,
		Name:          "Test User",
	}
}

func TestVerifyIDToken_Valid(t *testing.T) {
	fg := newFakeGoogle(t)
	c := fg.client()
	tok := fg.signToken(t, fg.kid, validPayload())
	cl, err := c.VerifyIDToken(context.Background(), tok, "nonce-abc")
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if cl.Sub != "google-sub-123" || cl.Email != "user@example.com" || !cl.EmailVerified || cl.Name != "Test User" {
		t.Fatalf("unexpected claims: %+v", cl)
	}
}

func TestVerifyIDToken_BadSignature(t *testing.T) {
	fg := newFakeGoogle(t)
	c := fg.client()
	// Sign with a DIFFERENT key but advertise the server's kid.
	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	tok := signWith(t, other, fg.kid, validPayload())
	if _, err := c.VerifyIDToken(context.Background(), tok, "nonce-abc"); err == nil {
		t.Fatal("expected signature failure")
	}
}

func TestVerifyIDToken_BadIssuer(t *testing.T) {
	fg := newFakeGoogle(t)
	c := fg.client()
	p := validPayload()
	p.Iss = "https://evil.example.com"
	tok := fg.signToken(t, fg.kid, p)
	if _, err := c.VerifyIDToken(context.Background(), tok, "nonce-abc"); err == nil {
		t.Fatal("expected issuer failure")
	}
}

func TestVerifyIDToken_BadAudience(t *testing.T) {
	fg := newFakeGoogle(t)
	c := fg.client()
	p := validPayload()
	p.Aud = "another-client-id"
	tok := fg.signToken(t, fg.kid, p)
	if _, err := c.VerifyIDToken(context.Background(), tok, "nonce-abc"); err == nil {
		t.Fatal("expected audience failure")
	}
}

func TestVerifyIDToken_Expired(t *testing.T) {
	fg := newFakeGoogle(t)
	c := fg.client()
	p := validPayload()
	p.Exp = time.Now().Add(-time.Minute).Unix()
	tok := fg.signToken(t, fg.kid, p)
	if _, err := c.VerifyIDToken(context.Background(), tok, "nonce-abc"); err == nil {
		t.Fatal("expected expiry failure")
	}
}

func TestVerifyIDToken_NonceMismatch(t *testing.T) {
	fg := newFakeGoogle(t)
	c := fg.client()
	tok := fg.signToken(t, fg.kid, validPayload())
	if _, err := c.VerifyIDToken(context.Background(), tok, "different-nonce"); err == nil {
		t.Fatal("expected nonce failure")
	}
}

func TestVerifyIDToken_KidMissRefetchOnce(t *testing.T) {
	fg := newFakeGoogle(t)
	c := fg.client()
	// First verify with the known kid fetches the JWKS once.
	tok := fg.signToken(t, fg.kid, validPayload())
	if _, err := c.VerifyIDToken(context.Background(), tok, "nonce-abc"); err != nil {
		t.Fatalf("verify: %v", err)
	}
	hitsAfterFirst := atomic.LoadInt32(&fg.jwksHits)
	// A token with an unknown kid must NOT trigger another fetch within the
	// min-refetch window (guards against JWKS hammering).
	badTok := fg.signToken(t, "unknown-kid", validPayload())
	if _, err := c.VerifyIDToken(context.Background(), badTok, "nonce-abc"); err == nil {
		t.Fatal("expected unknown-kid failure")
	}
	if got := atomic.LoadInt32(&fg.jwksHits); got != hitsAfterFirst {
		t.Fatalf("expected no refetch within window, hits %d→%d", hitsAfterFirst, got)
	}
}

func TestExchange(t *testing.T) {
	fg := newFakeGoogle(t)
	c := fg.client()
	fg.idToken = fg.signToken(t, fg.kid, validPayload())
	tok, err := c.Exchange(context.Background(), "auth-code", "verifier")
	if err != nil {
		t.Fatalf("exchange: %v", err)
	}
	if tok != fg.idToken {
		t.Fatalf("unexpected id_token")
	}
}

func TestAuthorizeURL(t *testing.T) {
	fg := newFakeGoogle(t)
	c := fg.client()
	u := c.AuthorizeURL("state-1", "nonce-1", "challenge-1")
	for _, want := range []string{
		"response_type=code",
		"code_challenge_method=S256",
		"code_challenge=challenge-1",
		"state=state-1",
		"nonce=nonce-1",
		"scope=openid+email+profile",
	} {
		if !strings.Contains(u, want) {
			t.Fatalf("authorize url missing %q: %s", want, u)
		}
	}
}

// TestChallengeS256Vector checks the RFC 7636 Appendix B S256 test vector.
func TestChallengeS256Vector(t *testing.T) {
	const verifier = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	const want = "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
	if got := ChallengeS256(verifier); got != want {
		t.Fatalf("S256 vector: got %q want %q", got, want)
	}
}

func TestNewVerifierLength(t *testing.T) {
	v, err := NewVerifier()
	if err != nil {
		t.Fatalf("new verifier: %v", err)
	}
	if len(v) != 64 {
		t.Fatalf("verifier length = %d, want 64", len(v))
	}
	// Sanity: length within RFC 7636 43–128.
	if n, _ := strconv.Atoi(strconv.Itoa(len(v))); n < 43 || n > 128 {
		t.Fatalf("verifier length out of range: %d", n)
	}
}
