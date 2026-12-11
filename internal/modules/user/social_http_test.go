package user

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestHTTPProvidersReflectsToggle(t *testing.T) {
	// Disabled.
	svc, _, _ := newSocialService(t, nil)
	rec := do(t, newTestRouter(svc), http.MethodGet, "/api/v1/auth/providers", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("providers status = %d", rec.Code)
	}
	var resp authProvidersResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.Data.Google.Enabled {
		t.Fatal("expected google disabled")
	}

	// Enabled.
	svc2, _, _ := newSocialService(t, &fakeOIDC{claims: verifiedClaims()})
	rec2 := do(t, newTestRouter(svc2), http.MethodGet, "/api/v1/auth/providers", "", nil)
	_ = json.Unmarshal(rec2.Body.Bytes(), &resp)
	if !resp.Data.Google.Enabled {
		t.Fatal("expected google enabled")
	}
}

func TestHTTPGoogleRoutes404WhenDisabled(t *testing.T) {
	svc, _, _ := newSocialService(t, nil)
	h := newTestRouter(svc)

	rec := do(t, h, http.MethodPost, "/api/v1/auth/google/start", "", map[string]any{})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("start (disabled) = %d, want 404", rec.Code)
	}
	rec = do(t, h, http.MethodPost, "/api/v1/auth/google/callback", "", map[string]string{"code": "c", "state": "s"})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("callback (disabled) = %d, want 404", rec.Code)
	}
}

func TestHTTPGoogleStartAndCallbackEnabled(t *testing.T) {
	svc, _, _ := newSocialService(t, &fakeOIDC{claims: verifiedClaims()})
	h := newTestRouter(svc)

	rec := do(t, h, http.MethodPost, "/api/v1/auth/google/start", "", map[string]any{})
	if rec.Code != http.StatusOK {
		t.Fatalf("start = %d: %s", rec.Code, rec.Body.String())
	}
	var start GoogleStartResult
	if err := json.Unmarshal(rec.Body.Bytes(), &start); err != nil || start.AuthorizeURL == "" || start.State == "" {
		t.Fatalf("bad start response: %s", rec.Body.String())
	}

	rec = do(t, h, http.MethodPost, "/api/v1/auth/google/callback", "", map[string]string{"code": "auth-code", "state": start.State})
	if rec.Code != http.StatusOK {
		t.Fatalf("callback = %d: %s", rec.Code, rec.Body.String())
	}
	var pair TokenPair
	if err := json.Unmarshal(rec.Body.Bytes(), &pair); err != nil || pair.AccessToken == "" {
		t.Fatalf("bad token pair: %s", rec.Body.String())
	}
}

func TestHTTPGoogleCallbackBadBody(t *testing.T) {
	svc, _, _ := newSocialService(t, &fakeOIDC{claims: verifiedClaims()})
	h := newTestRouter(svc)
	// Unknown field → DisallowUnknownFields rejects → 400.
	rec := do(t, h, http.MethodPost, "/api/v1/auth/google/callback", "", map[string]string{"nope": "x"})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad body = %d, want 400", rec.Code)
	}
}

func TestHTTPIdentitiesRequireAuth(t *testing.T) {
	svc, _, _ := newSocialService(t, &fakeOIDC{claims: verifiedClaims()})
	h := newTestRouter(svc)
	rec := do(t, h, http.MethodGet, "/api/v1/auth/identities", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("identities without auth = %d, want 401", rec.Code)
	}
}
