package capability_binding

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

func dataField(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v\nraw: %s", err, rec.Body.String())
	}
	return body.Data
}

func TestHTTPSetGetActiveHistory(t *testing.T) {
	svc := NewService(newFakeRepo())
	h := newTestRouter(svc)
	cap := uuid.New()
	m1, m2 := uuid.New(), uuid.New()

	// no active yet → 404
	rec := do(t, h, http.MethodGet, "/api/v1/capabilities/"+cap.String()+"/bindings/active", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("get active before set status = %d, want 404", rec.Code)
	}

	// set m1 active
	rec = do(t, h, http.MethodPost, "/api/v1/capabilities/"+cap.String()+"/bindings",
		map[string]any{"model_version_id": m1.String(), "note": "v1"})
	if rec.Code != http.StatusOK {
		t.Fatalf("set active status = %d\nraw: %s", rec.Code, rec.Body.String())
	}
	if dataField(t, rec)["model_version_id"] != m1.String() {
		t.Errorf("active binding model mismatch")
	}

	// set m2 active
	rec = do(t, h, http.MethodPost, "/api/v1/capabilities/"+cap.String()+"/bindings",
		map[string]any{"model_version_id": m2.String()})
	if rec.Code != http.StatusOK {
		t.Fatalf("set active m2 status = %d", rec.Code)
	}

	// get active → m2
	rec = do(t, h, http.MethodGet, "/api/v1/capabilities/"+cap.String()+"/bindings/active", nil)
	if rec.Code != http.StatusOK || dataField(t, rec)["model_version_id"] != m2.String() {
		t.Fatalf("active should be m2: %d %s", rec.Code, rec.Body.String())
	}

	// history → 2 bindings
	rec = do(t, h, http.MethodGet, "/api/v1/capabilities/"+cap.String()+"/bindings", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("history status = %d", rec.Code)
	}
	var list struct {
		Data []map[string]any `json:"data"`
	}
	json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list.Data) != 2 {
		t.Errorf("history len = %d, want 2", len(list.Data))
	}
}

func TestHTTPSetActiveValidation(t *testing.T) {
	svc := NewService(newFakeRepo())
	h := newTestRouter(svc)
	rec := do(t, h, http.MethodPost, "/api/v1/capabilities/"+uuid.New().String()+"/bindings",
		map[string]any{"model_version_id": "not-a-uuid"})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}
