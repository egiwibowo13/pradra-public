package ai_solution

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

func TestHTTPCreateGetUpdate(t *testing.T) {
	svc := NewService(newFakeRepo())
	h := newTestRouter(svc)
	ws := uuid.New()

	rec := do(t, h, http.MethodPost, "/api/v1/ai-solutions",
		map[string]any{"workspace_id": ws.String(), "name": "Asset Intel", "business_domain": "manufacturing",
			"metadata": map[string]any{"kpi": "downtime"}})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, want 201\nraw: %s", rec.Code, rec.Body.String())
	}
	id := dataField(t, rec)["id"].(string)
	if dataField(t, rec)["status"] != string(StatusDraft) {
		t.Errorf("status = %v, want draft", dataField(t, rec)["status"])
	}

	// get
	rec = do(t, h, http.MethodGet, "/api/v1/ai-solutions/"+id, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get status = %d", rec.Code)
	}

	// update
	rec = do(t, h, http.MethodPatch, "/api/v1/ai-solutions/"+id,
		map[string]any{"name": "Asset Intelligence"})
	if rec.Code != http.StatusOK {
		t.Fatalf("update status = %d\nraw: %s", rec.Code, rec.Body.String())
	}
	if dataField(t, rec)["name"] != "Asset Intelligence" {
		t.Errorf("name not updated")
	}
}

// TestHTTPCreateRejectsIsSample proves the public create path cannot mint a
// quota-exempt sample solution: is_sample is response-only (P-018 D2), absent
// from the request schema, so the decoder's DisallowUnknownFields refuses it.
func TestHTTPCreateRejectsIsSample(t *testing.T) {
	svc := NewService(newFakeRepo())
	h := newTestRouter(svc)
	rec := do(t, h, http.MethodPost, "/api/v1/ai-solutions",
		map[string]any{"workspace_id": uuid.New().String(), "name": "Sneaky", "is_sample": true})
	if rec.Code == http.StatusCreated {
		t.Fatalf("create accepted is_sample; want rejection, got 201")
	}
}

func TestHTTPListByWorkspace(t *testing.T) {
	svc := NewService(newFakeRepo())
	h := newTestRouter(svc)
	ws := uuid.New()
	for _, n := range []string{"aaa-sol", "bbb-sol", "ccc-sol"} {
		if rec := do(t, h, http.MethodPost, "/api/v1/ai-solutions",
			map[string]any{"workspace_id": ws.String(), "name": n}); rec.Code != http.StatusCreated {
			t.Fatalf("seed %s: %d %s", n, rec.Code, rec.Body.String())
		}
	}
	rec := do(t, h, http.MethodGet,
		"/api/v1/ai-solutions?workspace_id="+ws.String()+"&page=1&page_size=2", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d", rec.Code)
	}
	var body struct {
		Data []map[string]any `json:"data"`
		Page struct {
			TotalItems int `json:"total_items"`
			Size       int `json:"size"`
		} `json:"page"`
	}
	json.Unmarshal(rec.Body.Bytes(), &body)
	if body.Page.TotalItems != 3 || len(body.Data) != 2 {
		t.Errorf("total=%d len=%d, want 3/2", body.Page.TotalItems, len(body.Data))
	}
}

func TestHTTPListMissingWorkspace(t *testing.T) {
	svc := NewService(newFakeRepo())
	h := newTestRouter(svc)
	rec := do(t, h, http.MethodGet, "/api/v1/ai-solutions", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestHTTPLifecycle(t *testing.T) {
	svc := NewService(newFakeRepo())
	h := newTestRouter(svc)
	ws := uuid.New()
	rec := do(t, h, http.MethodPost, "/api/v1/ai-solutions",
		map[string]any{"workspace_id": ws.String(), "name": "Sol"})
	id := dataField(t, rec)["id"].(string)

	rec = do(t, h, http.MethodPost, "/api/v1/ai-solutions/"+id+"/activate", nil)
	if rec.Code != http.StatusOK || dataField(t, rec)["status"] != string(StatusActive) {
		t.Fatalf("activate: %d %s", rec.Code, rec.Body.String())
	}
	// illegal: activate an already-active solution → 422
	rec = do(t, h, http.MethodPost, "/api/v1/ai-solutions/"+id+"/activate", nil)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("double activate status = %d, want 422", rec.Code)
	}
	rec = do(t, h, http.MethodPost, "/api/v1/ai-solutions/"+id+"/deprecate", nil)
	if rec.Code != http.StatusOK || dataField(t, rec)["status"] != string(StatusDeprecated) {
		t.Fatalf("deprecate: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(t, h, http.MethodPost, "/api/v1/ai-solutions/"+id+"/archive", nil)
	if rec.Code != http.StatusOK || dataField(t, rec)["status"] != string(StatusArchived) {
		t.Fatalf("archive: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(t, h, http.MethodPost, "/api/v1/ai-solutions/"+id+"/revive", nil)
	if rec.Code != http.StatusOK || dataField(t, rec)["status"] != string(StatusDraft) {
		t.Fatalf("revive: %d %s", rec.Code, rec.Body.String())
	}
}

func TestHTTPGetNotFound(t *testing.T) {
	svc := NewService(newFakeRepo())
	h := newTestRouter(svc)
	rec := do(t, h, http.MethodGet, "/api/v1/ai-solutions/00000000-0000-0000-0000-000000000000", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}
