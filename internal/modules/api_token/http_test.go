package api_token

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

func newTestRouter(svc *Service, principal httpserver.Principal) http.Handler {
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := httpserver.WithPrincipal(r.Context(), principal)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	})
	r.Route("/api/v1", func(r chi.Router) {
		MountRoutes(r, svc)
	})
	return r
}

func do(t *testing.T, h http.Handler, method, target string, body any) *httptest.ResponseRecorder {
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
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func TestHTTPCreateListRevoke(t *testing.T) {
	svc := NewService(newFakeRepo())
	uid := uuid.New()
	h := newTestRouter(svc, httpserver.Principal{UserID: uid.String()})

	// create
	rec := do(t, h, http.MethodPost, "/api/v1/me/tokens",
		map[string]any{"name": "CI token", "scopes": []string{"read", "write"}})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, want 201\nraw: %s", rec.Code, rec.Body.String())
	}
	var res IssueResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if res.Plaintext == "" {
		t.Fatal("expected plaintext in create response")
	}
	tokenID := res.Token.ID.String()

	// list (masked — no plaintext)
	rec = do(t, h, http.MethodGet, "/api/v1/me/tokens", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d", rec.Code)
	}
	var list struct {
		Data []map[string]any `json:"data"`
	}
	json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list.Data) != 1 {
		t.Fatalf("len = %d, want 1", len(list.Data))
	}
	if list.Data[0]["plaintext"] != nil {
		t.Errorf("list must not expose plaintext")
	}
	if list.Data[0]["prefix"] == "" {
		t.Error("list should expose prefix")
	}

	// revoke
	rec = do(t, h, http.MethodDelete, "/api/v1/me/tokens/"+tokenID, nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("revoke status = %d, want 204", rec.Code)
	}
	// revoke again → 404
	rec = do(t, h, http.MethodDelete, "/api/v1/me/tokens/"+tokenID, nil)
	if rec.Code != http.StatusNotFound {
		t.Errorf("double revoke status = %d, want 404", rec.Code)
	}
}

func TestHTTPCreateValidation(t *testing.T) {
	svc := NewService(newFakeRepo())
	h := newTestRouter(svc, httpserver.Principal{UserID: uuid.New().String()})
	rec := do(t, h, http.MethodPost, "/api/v1/me/tokens",
		map[string]any{"name": "", "scopes": []string{"read"}})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", rec.Code)
	}
}

func TestHTTPUnauthenticated(t *testing.T) {
	svc := NewService(newFakeRepo())
	h := newTestRouter(svc, httpserver.Principal{}) // empty principal
	rec := do(t, h, http.MethodGet, "/api/v1/me/tokens", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}
