package organization

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/pkg/httpserver"
)

func newTestRouter(svc *Service) http.Handler {
	r := chi.NewRouter()
	r.Route("/api/v1", func(r chi.Router) {
		MountRoutes(r, svc)
	})
	return r
}

// newTestRouterWithPrincipal mirrors newTestRouter but also injects userID as
// the authenticated principal (or no principal at all when userID is
// uuid.Nil), for exercising the self-service /me/organizations endpoint.
func newTestRouterWithPrincipal(svc *Service, userID uuid.UUID) http.Handler {
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			if userID != uuid.Nil {
				ctx = httpserver.WithPrincipal(ctx, httpserver.Principal{UserID: userID.String()})
			}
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
			t.Fatalf("marshal body: %v", err)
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

func decodeData(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v\nraw: %s", err, rec.Body.String())
	}
	return body.Data
}

func TestHTTPCreateAndGet(t *testing.T) {
	svc := NewService(newFakeRepo())
	h := newTestRouter(svc)

	rec := do(t, h, http.MethodPost, "/api/v1/organizations",
		map[string]any{"name": "Acme", "slug": "acme",
			"config": map[string]any{"region": "us-east"}})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, want 201\nraw: %s", rec.Code, rec.Body.String())
	}
	data := decodeData(t, rec)
	id, _ := data["id"].(string)
	if id == "" {
		t.Fatalf("expected id, got %v", data)
	}
	if data["status"] != string(StatusProvisioned) {
		t.Errorf("status = %v, want provisioned", data["status"])
	}

	// GET the created org by id.
	rec = do(t, h, http.MethodGet, "/api/v1/organizations/"+id, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get status = %d, want 200", rec.Code)
	}
	got := decodeData(t, rec)
	if got["slug"] != "acme" {
		t.Errorf("slug = %v, want acme", got["slug"])
	}
}

func TestHTTPCreateValidation(t *testing.T) {
	svc := NewService(newFakeRepo())
	h := newTestRouter(svc)

	rec := do(t, h, http.MethodPost, "/api/v1/organizations",
		map[string]any{"name": "", "slug": "acme"})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422\nraw: %s", rec.Code, rec.Body.String())
	}
}

func TestHTTPCreateBadJSON(t *testing.T) {
	svc := NewService(newFakeRepo())
	h := newTestRouter(svc)

	r := httptest.NewRequest(http.MethodPost, "/api/v1/organizations",
		bytes.NewReader([]byte("{not json")))
	r.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestHTTPGetNotFound(t *testing.T) {
	svc := NewService(newFakeRepo())
	h := newTestRouter(svc)

	rec := do(t, h, http.MethodGet,
		"/api/v1/organizations/00000000-0000-0000-0000-000000000000", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404\nraw: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Error.Code != "NOT_FOUND" {
		t.Errorf("code = %q, want NOT_FOUND", body.Error.Code)
	}
}

func TestHTTPGetBadID(t *testing.T) {
	svc := NewService(newFakeRepo())
	h := newTestRouter(svc)

	rec := do(t, h, http.MethodGet, "/api/v1/organizations/not-a-uuid", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestHTTPList(t *testing.T) {
	svc := NewService(newFakeRepo())
	h := newTestRouter(svc)

	for _, slug := range []string{"acme", "globex", "initech"} {
		if rec := do(t, h, http.MethodPost, "/api/v1/organizations",
			map[string]any{"name": slug, "slug": slug}); rec.Code != http.StatusCreated {
			t.Fatalf("seed %s: %d %s", slug, rec.Code, rec.Body.String())
		}
	}

	rec := do(t, h, http.MethodGet, "/api/v1/organizations?page=1&page_size=2", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d, want 200", rec.Code)
	}
	var body struct {
		Data []map[string]any `json:"data"`
		Page struct {
			TotalItems int `json:"total_items"`
			Size       int `json:"size"`
		} `json:"page"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Page.TotalItems != 3 {
		t.Errorf("total_items = %d, want 3", body.Page.TotalItems)
	}
	if body.Page.Size != 2 {
		t.Errorf("size = %d, want 2", body.Page.Size)
	}
	if len(body.Data) != 2 {
		t.Errorf("data len = %d, want 2", len(body.Data))
	}
}

func TestHTTPUpdate(t *testing.T) {
	svc := NewService(newFakeRepo())
	h := newTestRouter(svc)

	rec := do(t, h, http.MethodPost, "/api/v1/organizations",
		map[string]any{"name": "Acme", "slug": "acme"})
	id := decodeData(t, rec)["id"].(string)

	rec = do(t, h, http.MethodPatch, "/api/v1/organizations/"+id,
		map[string]any{"name": "Acme Co",
			"config": map[string]any{"region": "eu-west"}})
	if rec.Code != http.StatusOK {
		t.Fatalf("update status = %d, want 200\nraw: %s", rec.Code, rec.Body.String())
	}
	got := decodeData(t, rec)
	if got["name"] != "Acme Co" {
		t.Errorf("name = %v, want Acme Co", got["name"])
	}
}

func TestHTTPDeleteAndLifecycle(t *testing.T) {
	svc := NewService(newFakeRepo())
	h := newTestRouter(svc)

	rec := do(t, h, http.MethodPost, "/api/v1/organizations",
		map[string]any{"name": "Acme", "slug": "acme"})
	id := decodeData(t, rec)["id"].(string)

	// activate: provisioned -> active
	rec = do(t, h, http.MethodPost, "/api/v1/organizations/"+id+"/activate", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("activate status = %d, want 200", rec.Code)
	}
	if decodeData(t, rec)["status"] != string(StatusActive) {
		t.Errorf("status = %v, want active", decodeData(t, rec)["status"])
	}

	// suspend: active -> suspended
	rec = do(t, h, http.MethodPost, "/api/v1/organizations/"+id+"/suspend", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("suspend status = %d, want 200", rec.Code)
	}

	// illegal: suspend a suspended org -> 422
	rec = do(t, h, http.MethodPost, "/api/v1/organizations/"+id+"/suspend", nil)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("double suspend status = %d, want 422", rec.Code)
	}

	// reactivate: suspended -> active
	rec = do(t, h, http.MethodPost, "/api/v1/organizations/"+id+"/reactivate", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("reactivate status = %d, want 200", rec.Code)
	}

	// delete
	rec = do(t, h, http.MethodDelete, "/api/v1/organizations/"+id, nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d, want 204", rec.Code)
	}
	// subsequent get -> 404
	rec = do(t, h, http.MethodGet, "/api/v1/organizations/"+id, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("get after delete status = %d, want 404", rec.Code)
	}
}

func TestHTTPMyOrganizationsScopedToOwnOrg(t *testing.T) {
	svc := NewService(newFakeRepo())
	mine, err := svc.Create(context.Background(), CreateInput{Name: "Mine Inc", Slug: "mine-inc"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(context.Background(), CreateInput{Name: "Someone Else", Slug: "someone-else"}); err != nil {
		t.Fatal(err)
	}
	uid := uuid.New()
	svc.SetAccessResolver(&fakeAccessResolver{ids: []uuid.UUID{mine.ID}})
	h := newTestRouterWithPrincipal(svc, uid)

	rec := do(t, h, http.MethodGet, "/api/v1/me/organizations", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\nraw: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Data []*Organization `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Data) != 1 || body.Data[0].ID != mine.ID {
		t.Fatalf("expected only %v, got %+v", mine.ID, body.Data)
	}
}

func TestHTTPMyOrganizationsRequiresAuth(t *testing.T) {
	svc := NewService(newFakeRepo())
	svc.SetAccessResolver(&fakeAccessResolver{})
	h := newTestRouterWithPrincipal(svc, uuid.Nil)

	rec := do(t, h, http.MethodGet, "/api/v1/me/organizations", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}
