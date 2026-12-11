package feature_engineering

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/dataset"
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

func newHTTPSvc(t *testing.T) (*Service, *fakeVersionSource) {
	t.Helper()
	dvID := uuid.New()
	dsID := uuid.New()
	vs := &fakeVersionSource{
		version: &dataset.Version{ID: dvID, DatasetID: dsID, VersionNumber: 1},
		content: "age,city,target\n30,Jakarta,yes\n25,Bandung,no\n",
	}
	return NewService(newFakeRepo(), vs, 10), vs
}

func TestHTTPCreateGetUpdateDelete(t *testing.T) {
	svc, vs := newHTTPSvc(t)
	h := newTestRouter(svc)
	target := "/api/v1/datasets/" + vs.version.DatasetID.String() + "/feature-sets"

	rec := do(t, h, http.MethodPost, target, map[string]any{
		"dataset_version_id": vs.version.ID.String(),
		"name":               "FS",
		"features": []map[string]any{
			{"column": "age", "name": "age", "role": "numerical", "encoding": "none", "scaling": "standard"},
			{"column": "city", "name": "city", "role": "categorical", "encoding": "label", "scaling": "none"},
		},
		"target_column": "target",
		"problem_type":  "classification",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	id := dataField(t, rec)["id"].(string)
	if dataField(t, rec)["status"] != string(StatusDraft) {
		t.Errorf("status = %v, want draft", dataField(t, rec)["status"])
	}

	// get
	rec = do(t, h, http.MethodGet, target+"/"+id, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get: %d", rec.Code)
	}

	// update
	rec = do(t, h, http.MethodPatch, target+"/"+id, map[string]any{"name": "FS2"})
	if rec.Code != http.StatusOK || dataField(t, rec)["name"] != "FS2" {
		t.Fatalf("update: %d %s", rec.Code, rec.Body.String())
	}

	// delete
	rec = do(t, h, http.MethodDelete, target+"/"+id, nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", rec.Code)
	}
	rec = do(t, h, http.MethodGet, target+"/"+id, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("get after delete: %d, want 404", rec.Code)
	}
}

func TestHTTPList(t *testing.T) {
	svc, vs := newHTTPSvc(t)
	h := newTestRouter(svc)
	target := "/api/v1/datasets/" + vs.version.DatasetID.String() + "/feature-sets"
	for _, n := range []string{"a", "b", "c"} {
		rec := do(t, h, http.MethodPost, target, map[string]any{"dataset_version_id": vs.version.ID.String(), "name": n})
		if rec.Code != http.StatusCreated {
			t.Fatalf("seed %s: %d %s", n, rec.Code, rec.Body.String())
		}
	}
	rec := do(t, h, http.MethodGet, target+"?page=1&page_size=2", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d", rec.Code)
	}
	var body struct {
		Data []map[string]any `json:"data"`
		Page struct {
			TotalItems int `json:"total_items"`
		} `json:"page"`
	}
	json.Unmarshal(rec.Body.Bytes(), &body)
	if body.Page.TotalItems != 3 || len(body.Data) != 2 {
		t.Errorf("total=%d len=%d, want 3/2", body.Page.TotalItems, len(body.Data))
	}
}

func TestHTTPPreview(t *testing.T) {
	svc, vs := newHTTPSvc(t)
	h := newTestRouter(svc)
	target := "/api/v1/datasets/" + vs.version.DatasetID.String() + "/feature-sets"
	rec := do(t, h, http.MethodPost, target, map[string]any{
		"dataset_version_id": vs.version.ID.String(),
		"name":               "PV",
		"features": []map[string]any{
			{"column": "age", "name": "age", "role": "numerical"},
			{"column": "city", "name": "city", "role": "categorical", "encoding": "label"},
		},
		"target_column": "target",
		"problem_type":  "classification",
	})
	id := dataField(t, rec)["id"].(string)
	rec = do(t, h, http.MethodPost, target+"/"+id+"/preview", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("preview: %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Data map[string]any `json:"data"`
	}
	json.Unmarshal(rec.Body.Bytes(), &body)
	rows := body.Data["rows"].([]any)
	if len(rows) != 2 {
		t.Errorf("preview rows = %d, want 2", len(rows))
	}
}

func TestHTTPCreateLeakage(t *testing.T) {
	svc, vs := newHTTPSvc(t)
	h := newTestRouter(svc)
	target := "/api/v1/datasets/" + vs.version.DatasetID.String() + "/feature-sets"
	rec := do(t, h, http.MethodPost, target, map[string]any{
		"dataset_version_id": vs.version.ID.String(),
		"name":               "L",
		"features": []map[string]any{
			{"column": "target", "name": "t", "role": "categorical", "encoding": "label"},
		},
		"target_column": "target",
		"problem_type":  "classification",
	})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("leakage: %d, want 422\n%s", rec.Code, rec.Body.String())
	}
}

func TestHTTPCreateVersionNotFound(t *testing.T) {
	svc, vs := newHTTPSvc(t)
	h := newTestRouter(svc)
	target := "/api/v1/datasets/" + vs.version.DatasetID.String() + "/feature-sets"
	rec := do(t, h, http.MethodPost, target, map[string]any{
		"dataset_version_id": uuid.New().String(),
		"name":               "X",
	})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("version not found: %d, want 404\n%s", rec.Code, rec.Body.String())
	}
}

func TestHTTPCreateListGetDownloadVersion(t *testing.T) {
	svc, vs := newHTTPSvc(t)
	svc.SetVersionRepository(newFakeFSVersionRepo())
	svc.SetStorage(newFakeFSStorage())
	h := newTestRouter(svc)
	target := "/api/v1/datasets/" + vs.version.DatasetID.String() + "/feature-sets"

	rec := do(t, h, http.MethodPost, target, map[string]any{
		"dataset_version_id": vs.version.ID.String(),
		"name":               "V",
		"features": []map[string]any{
			{"column": "age", "name": "age", "role": "numerical"},
			{"column": "city", "name": "city", "role": "categorical", "encoding": "label"},
		},
		"target_column": "target",
		"problem_type":  "classification",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	fsID := dataField(t, rec)["id"].(string)

	// create version
	rec = do(t, h, http.MethodPost, target+"/"+fsID+"/versions", nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create version: %d %s", rec.Code, rec.Body.String())
	}
	var vbody struct {
		Data map[string]any
	}
	json.Unmarshal(rec.Body.Bytes(), &vbody)
	verID := vbody.Data["id"].(string)
	if vbody.Data["version_number"].(float64) != 1 {
		t.Errorf("version_number = %v, want 1", vbody.Data["version_number"])
	}

	// list versions
	rec = do(t, h, http.MethodGet, target+"/"+fsID+"/versions", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list versions: %d %s", rec.Code, rec.Body.String())
	}
	var lbody struct {
		Data []map[string]any
	}
	json.Unmarshal(rec.Body.Bytes(), &lbody)
	if len(lbody.Data) != 1 {
		t.Errorf("versions len = %d, want 1", len(lbody.Data))
	}

	// get version
	rec = do(t, h, http.MethodGet, target+"/"+fsID+"/versions/"+verID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get version: %d", rec.Code)
	}

	// download version
	rec = do(t, h, http.MethodGet, target+"/"+fsID+"/versions/"+verID+"/download", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("download version: %d", rec.Code)
	}
	if rec.Body.Len() == 0 {
		t.Error("download returned empty body")
	}
}
