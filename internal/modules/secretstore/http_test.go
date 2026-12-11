package secretstore

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func testRouter(t *testing.T) (*chi.Mux, *Service) {
	t.Helper()
	svc, _ := newTestService(t)
	r := chi.NewRouter()
	MountRoutes(r, svc, nil) // nil authz disables RBAC enforcement, same as other modules' tests
	return r, svc
}

func doJSON(t *testing.T, r http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestHTTPCreateNeverLeaksPayload(t *testing.T) {
	r, _ := testRouter(t)
	orgID := uuid.New()

	rec := doJSON(t, r, http.MethodPost, "/organizations/"+orgID.String()+"/secrets", secretRequest{
		Name: "openai-key", Type: TypeLLMAPIKey, Payload: Payload{"api_key": "sk-super-secret-value"},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if bytes.Contains(rec.Body.Bytes(), []byte("sk-super-secret-value")) {
		t.Fatalf("create response leaked payload: %s", rec.Body.String())
	}
	var created secretResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if created.Data.Hint["last4"] != "****alue" {
		t.Fatalf("hint = %v", created.Data.Hint)
	}

	rec = doJSON(t, r, http.MethodGet, "/organizations/"+orgID.String()+"/secrets/"+created.Data.ID.String(), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get status = %d", rec.Code)
	}
	if bytes.Contains(rec.Body.Bytes(), []byte("sk-super-secret-value")) {
		t.Fatalf("get response leaked payload: %s", rec.Body.String())
	}
}

func TestHTTPCrossOrgGetIsNotFound(t *testing.T) {
	r, _ := testRouter(t)
	orgA, orgB := uuid.New(), uuid.New()

	rec := doJSON(t, r, http.MethodPost, "/organizations/"+orgA.String()+"/secrets", secretRequest{
		Name: "k", Type: TypeOpaque, Payload: Payload{"value": "v"},
	})
	var created secretResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &created)

	rec = doJSON(t, r, http.MethodGet, "/organizations/"+orgB.String()+"/secrets/"+created.Data.ID.String(), nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-org get status = %d, want 404", rec.Code)
	}
}

func TestHTTPDeleteInUseReturnsConflict(t *testing.T) {
	r, svc := testRouter(t)
	svc.AddReferenceCounter(countingCounter{n: 3})
	orgID := uuid.New()

	rec := doJSON(t, r, http.MethodPost, "/organizations/"+orgID.String()+"/secrets", secretRequest{
		Name: "k", Type: TypeOpaque, Payload: Payload{"value": "v"},
	})
	var created secretResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &created)

	rec = doJSON(t, r, http.MethodDelete, "/organizations/"+orgID.String()+"/secrets/"+created.Data.ID.String(), nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("delete-in-use status = %d, want 409, body=%s", rec.Code, rec.Body.String())
	}
}

func TestHTTPRotate(t *testing.T) {
	r, _ := testRouter(t)
	orgID := uuid.New()

	rec := doJSON(t, r, http.MethodPost, "/organizations/"+orgID.String()+"/secrets", secretRequest{
		Name: "k", Type: TypeLLMAPIKey, Payload: Payload{"api_key": "old-value-1234"},
	})
	var created secretResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &created)

	rec = doJSON(t, r, http.MethodPost, "/organizations/"+orgID.String()+"/secrets/"+created.Data.ID.String()+"/rotate", rotateRequest{
		Payload: Payload{"api_key": "new-value-5678"},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("rotate status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var rotated secretResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &rotated); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if rotated.Data.RotatedAt == nil {
		t.Fatal("rotated_at should be set")
	}
	if rotated.Data.Hint["last4"] != "****5678" {
		t.Fatalf("hint after rotate = %v", rotated.Data.Hint)
	}
}
