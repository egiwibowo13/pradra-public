package workspace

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
	orgID := uuid.New()

	rec := do(t, h, http.MethodPost, "/api/v1/workspaces",
		map[string]any{"organization_id": orgID.String(), "name": "Asset Intel", "slug": "asset-intel"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, want 201\nraw: %s", rec.Code, rec.Body.String())
	}
	id := dataField(t, rec)["id"].(string)

	// get
	rec = do(t, h, http.MethodGet, "/api/v1/workspaces/"+id, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get status = %d", rec.Code)
	}

	// update
	rec = do(t, h, http.MethodPatch, "/api/v1/workspaces/"+id,
		map[string]any{"name": "Asset Intel 2"})
	if rec.Code != http.StatusOK {
		t.Fatalf("update status = %d\nraw: %s", rec.Code, rec.Body.String())
	}
	if dataField(t, rec)["name"] != "Asset Intel 2" {
		t.Errorf("name not updated")
	}
}

func TestHTTPCreateMissingOrg(t *testing.T) {
	svc := NewService(newFakeRepo())
	h := newTestRouter(svc)
	rec := do(t, h, http.MethodPost, "/api/v1/workspaces",
		map[string]any{"name": "A", "slug": "a"})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestHTTPListRequiresOrgQuery(t *testing.T) {
	svc := NewService(newFakeRepo())
	h := newTestRouter(svc)
	rec := do(t, h, http.MethodGet, "/api/v1/workspaces", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (missing organization_id)", rec.Code)
	}
}

func TestHTTPListByOrg(t *testing.T) {
	svc := NewService(newFakeRepo())
	h := newTestRouter(svc)
	orgID := uuid.New()
	for _, s := range []string{"aaa", "bbb", "ccc"} {
		if rec := do(t, h, http.MethodPost, "/api/v1/workspaces",
			map[string]any{"organization_id": orgID.String(), "name": s, "slug": s}); rec.Code != http.StatusCreated {
			t.Fatalf("seed %s: %d %s", s, rec.Code, rec.Body.String())
		}
	}
	rec := do(t, h, http.MethodGet,
		"/api/v1/workspaces?organization_id="+orgID.String()+"&page=1&page_size=2", nil)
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
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Page.TotalItems != 3 || len(body.Data) != 2 {
		t.Errorf("total=%d len=%d, want 3/2", body.Page.TotalItems, len(body.Data))
	}
}

func TestHTTPLifecycle(t *testing.T) {
	svc := NewService(newFakeRepo())
	h := newTestRouter(svc)
	orgID := uuid.New()
	rec := do(t, h, http.MethodPost, "/api/v1/workspaces",
		map[string]any{"organization_id": orgID.String(), "name": "A", "slug": "aaa"})
	id := dataField(t, rec)["id"].(string)

	rec = do(t, h, http.MethodPost, "/api/v1/workspaces/"+id+"/archive", nil)
	if rec.Code != http.StatusOK || dataField(t, rec)["status"] != string(StatusArchived) {
		t.Fatalf("archive: %d %s", rec.Code, rec.Body.String())
	}
	// illegal: archive an archived workspace -> 422
	rec = do(t, h, http.MethodPost, "/api/v1/workspaces/"+id+"/archive", nil)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("double archive status = %d, want 422", rec.Code)
	}
	rec = do(t, h, http.MethodPost, "/api/v1/workspaces/"+id+"/restore", nil)
	if rec.Code != http.StatusOK || dataField(t, rec)["status"] != string(StatusActive) {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(t, h, http.MethodDelete, "/api/v1/workspaces/"+id, nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d, want 204", rec.Code)
	}
}

func TestHTTPMembers(t *testing.T) {
	svc := NewService(newFakeRepo())
	h := newTestRouter(svc)
	orgID := uuid.New()
	rec := do(t, h, http.MethodPost, "/api/v1/workspaces",
		map[string]any{"organization_id": orgID.String(), "name": "A", "slug": "aaa"})
	wsID := dataField(t, rec)["id"].(string)
	uid := uuid.New()

	// add
	rec = do(t, h, http.MethodPost, "/api/v1/workspaces/"+wsID+"/members",
		map[string]any{"user_id": uid.String()})
	if rec.Code != http.StatusCreated {
		t.Fatalf("add member status = %d\nraw: %s", rec.Code, rec.Body.String())
	}
	// duplicate -> 409
	rec = do(t, h, http.MethodPost, "/api/v1/workspaces/"+wsID+"/members",
		map[string]any{"user_id": uid.String()})
	if rec.Code != http.StatusConflict {
		t.Errorf("duplicate member status = %d, want 409", rec.Code)
	}
	// list
	rec = do(t, h, http.MethodGet, "/api/v1/workspaces/"+wsID+"/members", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list members status = %d", rec.Code)
	}
	var list struct {
		Data []map[string]any `json:"data"`
	}
	json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list.Data) != 1 {
		t.Errorf("members = %d, want 1", len(list.Data))
	}
	// remove
	rec = do(t, h, http.MethodDelete, "/api/v1/workspaces/"+wsID+"/members/"+uid.String(), nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("remove member status = %d, want 204", rec.Code)
	}
	// remove again -> 404
	rec = do(t, h, http.MethodDelete, "/api/v1/workspaces/"+wsID+"/members/"+uid.String(), nil)
	if rec.Code != http.StatusNotFound {
		t.Errorf("remove absent member status = %d, want 404", rec.Code)
	}
}
