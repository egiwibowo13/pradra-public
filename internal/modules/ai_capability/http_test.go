package ai_capability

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

func TestHTTPCreateListGetUpdateDelete(t *testing.T) {
	svc := NewService(newFakeRepo())
	h := newTestRouter(svc)
	sol := uuid.New()

	// create under solution
	rec := do(t, h, http.MethodPost, "/api/v1/ai-solutions/"+sol.String()+"/capabilities",
		map[string]any{"name": "Predictive Maintenance", "type": "classification",
			"input_schema": map[string]any{"inputs": []any{
				map[string]any{"name": "age", "type": "number"}}}})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, want 201\nraw: %s", rec.Code, rec.Body.String())
	}
	id := dataField(t, rec)["id"].(string)
	if dataField(t, rec)["status"] != string(StatusDraft) {
		t.Errorf("status = %v, want draft", dataField(t, rec)["status"])
	}

	// list per solution
	rec = do(t, h, http.MethodGet, "/api/v1/ai-solutions/"+sol.String()+"/capabilities", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d", rec.Code)
	}
	var list struct {
		Data []map[string]any `json:"data"`
	}
	json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list.Data) != 1 {
		t.Errorf("len = %d, want 1", len(list.Data))
	}

	// get by id
	rec = do(t, h, http.MethodGet, "/api/v1/capabilities/"+id, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get status = %d", rec.Code)
	}

	// update
	rec = do(t, h, http.MethodPatch, "/api/v1/capabilities/"+id,
		map[string]any{"name": "Predictive Maint v2"})
	if rec.Code != http.StatusOK {
		t.Fatalf("update status = %d\nraw: %s", rec.Code, rec.Body.String())
	}
	if dataField(t, rec)["name"] != "Predictive Maint v2" {
		t.Errorf("name not updated")
	}

	// delete
	rec = do(t, h, http.MethodDelete, "/api/v1/capabilities/"+id, nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d, want 204", rec.Code)
	}
	// get after delete → 404
	rec = do(t, h, http.MethodGet, "/api/v1/capabilities/"+id, nil)
	if rec.Code != http.StatusNotFound {
		t.Errorf("get after delete status = %d, want 404", rec.Code)
	}
}

func TestHTTPCreateValidation(t *testing.T) {
	svc := NewService(newFakeRepo())
	h := newTestRouter(svc)
	sol := uuid.New()
	rec := do(t, h, http.MethodPost, "/api/v1/ai-solutions/"+sol.String()+"/capabilities",
		map[string]any{"name": "Cap", "type": "bogus"})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", rec.Code)
	}
}
