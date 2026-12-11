package deployment

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func newTestRouter(svc *Service) http.Handler {
	r := chi.NewRouter()
	r.Route("/api/v1", func(r chi.Router) {
		MountRoutes(r, svc)
	})
	return r
}

func do(t *testing.T, h http.Handler, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var r *http.Request
	if body != nil {
		b, _ := json.Marshal(body)
		r = httptest.NewRequest(method, target, bytes.NewReader(b))
		r.Header.Set("Content-Type", "application/json")
	} else {
		r = httptest.NewRequest(method, target, nil)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func newHTTPSvc(t *testing.T) (*Service, uuid.UUID) {
	t.Helper()
	m := prodModel()
	svc := NewService(newFakeRepo(), &fakeProvisioner{})
	svc.SetModelSource(&fakeModels{model: m})
	return svc, m.ID
}

func TestHTTPCreateLifecycle(t *testing.T) {
	svc, modelID := newHTTPSvc(t)
	h := newTestRouter(svc)

	// Create → 201 running
	rec := do(t, h, http.MethodPost, "/api/v1/deployments", map[string]any{
		"capability_id":    uuid.New().String(),
		"model_version_id": modelID.String(),
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, want 201; body=%s", rec.Code, rec.Body.String())
	}
	var created struct {
		Data Deployment `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode: %v", err)
	}
	id := created.Data.ID
	if created.Data.Status != StatusRunning {
		t.Fatalf("status = %s, want running", created.Data.Status)
	}

	// Health → 200
	rec = do(t, h, http.MethodGet, "/api/v1/deployments/"+id.String()+"/health", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("health status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}

	// Stop → 200 stopped, health now 503
	rec = do(t, h, http.MethodPost, "/api/v1/deployments/"+id.String()+"/stop", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("stop status = %d, want 200", rec.Code)
	}
	rec = do(t, h, http.MethodGet, "/api/v1/deployments/"+id.String()+"/health", nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("health-after-stop status = %d, want 503", rec.Code)
	}

	// Delete → 204, then 404 on get
	rec = do(t, h, http.MethodDelete, "/api/v1/deployments/"+id.String(), nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d, want 204", rec.Code)
	}
	rec = do(t, h, http.MethodGet, "/api/v1/deployments/"+id.String(), nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("get-after-delete status = %d, want 404", rec.Code)
	}
}

func TestHTTPCreateValidation(t *testing.T) {
	svc, _ := newHTTPSvc(t)
	h := newTestRouter(svc)

	rec := do(t, h, http.MethodPost, "/api/v1/deployments", map[string]any{
		"capability_id": uuid.New().String(),
	})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("missing model_version_id status = %d, want 422", rec.Code)
	}
}

func TestHTTPListRequiresScope(t *testing.T) {
	svc, _ := newHTTPSvc(t)
	h := newTestRouter(svc)

	rec := do(t, h, http.MethodGet, "/api/v1/deployments", nil)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unscoped list status = %d, want 422", rec.Code)
	}
}
