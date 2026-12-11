package user

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/aiforge/aiforge/internal/pkg/auth"
	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

// newTestRouter builds a chi router that mirrors the real /api/v1 wiring:
// public /auth/* routes bypass auth, everything else (incl. /me) requires a
// valid access token via the real Auth middleware.
func newTestRouter(svc *Service) http.Handler {
	tm := auth.New("test-secret", time.Minute, time.Hour)
	r := chi.NewRouter()
	r.Route("/api/v1", func(r chi.Router) {
		r.Use(httpserver.Auth(func(ctx context.Context, token string) (httpserver.Principal, error) {
			c, err := tm.Verify(token)
			if err != nil {
				return httpserver.Principal{}, err
			}
			if c.TokenType != auth.TokenAccess {
				return httpserver.Principal{}, errInvalid
			}
			return httpserver.Principal{UserID: c.Subject}, nil
		}))
		MountPublicRoutes(r, svc)
		MountProtectedRoutes(r, svc)
	})
	return r
}

var errInvalid = errInvalidToken()

func errInvalidToken() error { return &invalidTokErr{} }

type invalidTokErr struct{}

func (invalidTokErr) Error() string { return "not an access token" }

func do(t *testing.T, h http.Handler, method, target, bearer string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var r *http.Request
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		r = httptest.NewRequest(method, target, bytes.NewReader(b))
		r.Header.Set("Content-Type", "application/json")
	} else {
		r = httptest.NewRequest(method, target, nil)
	}
	if bearer != "" {
		r.Header.Set("Authorization", "Bearer "+bearer)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func TestHTTPRegisterLoginRefreshMe(t *testing.T) {
	repo := newFakeRepo()
	svc := NewService(repo, auth.New("test-secret", time.Minute, time.Hour))
	svc.SetOrgProvisioner(newFakeOrgProvisioner())
	h := newTestRouter(svc)

	// register
	rec := do(t, h, http.MethodPost, "/api/v1/auth/register", "",
		map[string]any{
			"email": "alice@example.com", "password": "password1", "display_name": "Alice",
			"organization_name": "Alice Inc",
		})
	if rec.Code != http.StatusCreated {
		t.Fatalf("register status = %d, want 201\nraw: %s", rec.Code, rec.Body.String())
	}
	var registerBody struct {
		Data struct {
			Email string `json:"email"`
		} `json:"data"`
		Organization struct {
			Name string `json:"name"`
			Slug string `json:"slug"`
		} `json:"organization"`
		Workspace struct {
			Name string `json:"name"`
			Slug string `json:"slug"`
		} `json:"workspace"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &registerBody); err != nil {
		t.Fatalf("decode register response: %v", err)
	}
	if registerBody.Organization.Slug != "alice-inc" {
		t.Errorf("organization slug = %q, want alice-inc", registerBody.Organization.Slug)
	}
	if registerBody.Workspace.Slug != "default" {
		t.Errorf("expected a default workspace in the register response, got %+v", registerBody.Workspace)
	}

	// A fresh registration is unverified; verify before logging in (P-019).
	verifyUser(repo, "alice@example.com")

	// login
	rec = do(t, h, http.MethodPost, "/api/v1/auth/login", "",
		map[string]any{"email": "alice@example.com", "password": "password1"})
	if rec.Code != http.StatusOK {
		t.Fatalf("login status = %d, want 200\nraw: %s", rec.Code, rec.Body.String())
	}
	var pair TokenPair
	if err := json.Unmarshal(rec.Body.Bytes(), &pair); err != nil {
		t.Fatalf("decode token pair: %v", err)
	}
	if pair.AccessToken == "" || pair.RefreshToken == "" {
		t.Fatal("expected tokens in login response")
	}

	// /me without token → 401
	rec = do(t, h, http.MethodGet, "/api/v1/me", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("me without token status = %d, want 401", rec.Code)
	}

	// /me with access token → 200
	rec = do(t, h, http.MethodGet, "/api/v1/me", pair.AccessToken, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("me with token status = %d, want 200\nraw: %s", rec.Code, rec.Body.String())
	}
	var meBody struct {
		Data struct {
			Email string `json:"email"`
		} `json:"data"`
	}
	json.Unmarshal(rec.Body.Bytes(), &meBody)
	if meBody.Data.Email != "alice@example.com" {
		t.Errorf("me email = %q, want alice@example.com", meBody.Data.Email)
	}

	// refresh
	rec = do(t, h, http.MethodPost, "/api/v1/auth/refresh", "",
		map[string]any{"refresh_token": pair.RefreshToken})
	if rec.Code != http.StatusOK {
		t.Fatalf("refresh status = %d, want 200\nraw: %s", rec.Code, rec.Body.String())
	}
	var pair2 TokenPair
	json.Unmarshal(rec.Body.Bytes(), &pair2)
	if pair2.RefreshToken == pair.RefreshToken {
		t.Error("refresh token did not rotate")
	}

	// logout
	rec = do(t, h, http.MethodPost, "/api/v1/auth/logout", "",
		map[string]any{"refresh_token": pair2.RefreshToken})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("logout status = %d, want 204", rec.Code)
	}
	// refresh after logout → 401
	rec = do(t, h, http.MethodPost, "/api/v1/auth/refresh", "",
		map[string]any{"refresh_token": pair2.RefreshToken})
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("refresh after logout status = %d, want 401", rec.Code)
	}
}

func TestHTTPLoginWrongPassword(t *testing.T) {
	svc := NewService(newFakeRepo(), auth.New("test-secret", time.Minute, time.Hour))
	svc.SetOrgProvisioner(newFakeOrgProvisioner())
	h := newTestRouter(svc)
	do(t, h, http.MethodPost, "/api/v1/auth/register", "",
		map[string]any{"email": "bob@example.com", "password": "password1", "organization_name": "Bob LLC"})

	rec := do(t, h, http.MethodPost, "/api/v1/auth/login", "",
		map[string]any{"email": "bob@example.com", "password": "wrong"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong password status = %d, want 401", rec.Code)
	}
}

func TestHTTPRegisterRequiresOrganizationName(t *testing.T) {
	svc := NewService(newFakeRepo(), auth.New("test-secret", time.Minute, time.Hour))
	svc.SetOrgProvisioner(newFakeOrgProvisioner())
	h := newTestRouter(svc)

	rec := do(t, h, http.MethodPost, "/api/v1/auth/register", "",
		map[string]any{"email": "noorg@example.com", "password": "password1"})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("register without organization_name status = %d, want 422\nraw: %s", rec.Code, rec.Body.String())
	}
}

func TestHTTPRegisterSlugConflict(t *testing.T) {
	repo := newFakeRepo()
	svc := NewService(repo, auth.New("test-secret", time.Minute, time.Hour))
	provisioner := newFakeOrgProvisioner()
	provisioner.slugs["taken-slug"] = true
	svc.SetOrgProvisioner(provisioner)
	h := newTestRouter(svc)

	rec := do(t, h, http.MethodPost, "/api/v1/auth/register", "",
		map[string]any{
			"email": "clash@example.com", "password": "password1",
			"organization_name": "Clash Co", "organization_slug": "taken-slug",
		})
	if rec.Code != http.StatusConflict {
		t.Fatalf("register with taken slug status = %d, want 409\nraw: %s", rec.Code, rec.Body.String())
	}
	if _, err := repo.GetByEmail(context.Background(), "clash@example.com"); err == nil {
		t.Fatal("expected user to be rolled back on org slug conflict")
	}
}

func TestHTTPProtectedRouteRejectsBadToken(t *testing.T) {
	svc := NewService(newFakeRepo(), auth.New("test-secret", time.Minute, time.Hour))
	h := newTestRouter(svc)
	rec := do(t, h, http.MethodGet, "/api/v1/me", "garbage.token", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("bad token status = %d, want 401", rec.Code)
	}
}

func TestHTTPForgotPasswordSameResponseKnownAndUnknownEmail(t *testing.T) {
	svc := NewService(newFakeRepo(), auth.New("test-secret", time.Minute, time.Hour))
	svc.SetOrgProvisioner(newFakeOrgProvisioner())
	svc.SetMailer(&fakeMailer{})
	h := newTestRouter(svc)
	do(t, h, http.MethodPost, "/api/v1/auth/register", "",
		map[string]any{"email": "ivy@example.com", "password": "password1", "organization_name": "Ivy Co"})

	known := do(t, h, http.MethodPost, "/api/v1/auth/forgot-password", "",
		map[string]any{"email": "ivy@example.com"})
	unknown := do(t, h, http.MethodPost, "/api/v1/auth/forgot-password", "",
		map[string]any{"email": "nobody@example.com"})

	if known.Code != http.StatusAccepted || unknown.Code != http.StatusAccepted {
		t.Fatalf("both known and unknown email must return 202, got known=%d unknown=%d", known.Code, unknown.Code)
	}
	if known.Body.String() != unknown.Body.String() {
		t.Fatalf("response body must be identical for known/unknown email (no enumeration): %q vs %q",
			known.Body.String(), unknown.Body.String())
	}
}

func TestHTTPForgotPasswordThenResetEndToEnd(t *testing.T) {
	repo := newFakeRepo()
	svc := NewService(repo, auth.New("test-secret", time.Minute, time.Hour))
	svc.SetOrgProvisioner(newFakeOrgProvisioner())
	m := &fakeMailer{}
	svc.SetMailer(m)
	svc.SetFrontendURL("https://app.example.com")
	h := newTestRouter(svc)
	do(t, h, http.MethodPost, "/api/v1/auth/register", "",
		map[string]any{"email": "jack@example.com", "password": "password1", "organization_name": "Jack Co"})
	// Verify so the final login (after reset) succeeds past the P-019 gate.
	verifyUser(repo, "jack@example.com")

	rec := do(t, h, http.MethodPost, "/api/v1/auth/forgot-password", "",
		map[string]any{"email": "jack@example.com"})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("forgot-password status = %d, want 202", rec.Code)
	}
	token := tokenFromBody(t, m.body)

	rec = do(t, h, http.MethodPost, "/api/v1/auth/reset-password", "",
		map[string]any{"token": token, "new_password": "newpassword1"})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("reset-password status = %d, want 204\nraw: %s", rec.Code, rec.Body.String())
	}

	rec = do(t, h, http.MethodPost, "/api/v1/auth/login", "",
		map[string]any{"email": "jack@example.com", "password": "newpassword1"})
	if rec.Code != http.StatusOK {
		t.Fatalf("login with new password status = %d, want 200", rec.Code)
	}
}

func TestHTTPResetPasswordInvalidToken(t *testing.T) {
	svc := NewService(newFakeRepo(), auth.New("test-secret", time.Minute, time.Hour))
	h := newTestRouter(svc)
	rec := do(t, h, http.MethodPost, "/api/v1/auth/reset-password", "",
		map[string]any{"token": "bogus", "new_password": "newpassword1"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("reset-password with bogus token status = %d, want 401\nraw: %s", rec.Code, rec.Body.String())
	}
}
