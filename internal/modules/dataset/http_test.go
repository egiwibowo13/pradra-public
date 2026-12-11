package dataset

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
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

func do(t *testing.T, h http.Handler, method, target string, body io.Reader, ct string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, target, body)
	if ct != "" {
		r.Header.Set("Content-Type", ct)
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

// multipartUpload builds a multipart/form-data body with the given fields and
// a single file part.
func multipartUpload(t *testing.T, fields map[string]string, filename, fileContent string) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for k, v := range fields {
		if err := w.WriteField(k, v); err != nil {
			t.Fatalf("write field %s: %v", k, err)
		}
	}
	fw, err := w.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, err := fw.Write([]byte(fileContent)); err != nil {
		t.Fatalf("write file: %v", err)
	}
	w.Close()
	return &buf, w.FormDataContentType()
}

func TestHTTPUploadAndGet(t *testing.T) {
	svc := NewService(newFakeRepo(), newFakeStorage(), 1<<20)
	h := newTestRouter(svc)
	ws := uuid.New()
	body, ct := multipartUpload(t, map[string]string{
		"workspace_id": ws.String(),
		"name":         "Telemetry",
		"description":  "machine telemetry",
	}, "telemetry.csv", "a,b\n1,2\n3,4\n")

	rec := do(t, h, http.MethodPost, "/api/v1/datasets", body, ct)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload status = %d, want 201\nraw: %s", rec.Code, rec.Body.String())
	}
	id := dataField(t, rec)["id"].(string)
	if dataField(t, rec)["status"] != string(StatusValidated) {
		t.Errorf("status = %v, want validated (upload triggers validation)", dataField(t, rec)["status"])
	}

	// get
	rec = do(t, h, http.MethodGet, "/api/v1/datasets/"+id, nil, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get status = %d", rec.Code)
	}
	if dataField(t, rec)["name"] != "Telemetry" {
		t.Errorf("name mismatch: %v", dataField(t, rec)["name"])
	}
}

func TestHTTPUploadMissingFile(t *testing.T) {
	svc := NewService(newFakeRepo(), newFakeStorage(), 1<<20)
	h := newTestRouter(svc)
	ws := uuid.New()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("workspace_id", ws.String())
	_ = mw.WriteField("name", "X")
	mw.Close()
	rec := do(t, h, http.MethodPost, "/api/v1/datasets", &buf, mw.FormDataContentType())
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400\nraw: %s", rec.Code, rec.Body.String())
	}
}

func TestHTTPUploadMissingWorkspace(t *testing.T) {
	svc := NewService(newFakeRepo(), newFakeStorage(), 1<<20)
	h := newTestRouter(svc)
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("name", "X")
	fw, _ := mw.CreateFormFile("file", "x.csv")
	fw.Write([]byte("a\n"))
	mw.Close()
	rec := do(t, h, http.MethodPost, "/api/v1/datasets", &buf, mw.FormDataContentType())
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestHTTPDownload(t *testing.T) {
	svc := NewService(newFakeRepo(), newFakeStorage(), 1<<20)
	h := newTestRouter(svc)
	ws := uuid.New()
	content := "a,b\n1,2\n"
	body, ct := multipartUpload(t, map[string]string{"workspace_id": ws.String(), "name": "DL"}, "dl.csv", content)
	rec := do(t, h, http.MethodPost, "/api/v1/datasets", body, ct)
	id := dataField(t, rec)["id"].(string)

	rec = do(t, h, http.MethodGet, "/api/v1/datasets/"+id+"/download", nil, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("download status = %d, want 200", rec.Code)
	}
	if rec.Body.String() != content {
		t.Errorf("downloaded content = %q, want %q", rec.Body.String(), content)
	}
	if !strings.Contains(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Errorf("expected attachment content-disposition, got %q", rec.Header().Get("Content-Disposition"))
	}
}

func TestHTTPList(t *testing.T) {
	svc := NewService(newFakeRepo(), newFakeStorage(), 1<<20)
	h := newTestRouter(svc)
	ws := uuid.New()
	for _, n := range []string{"a", "b", "c"} {
		body, ct := multipartUpload(t, map[string]string{"workspace_id": ws.String(), "name": n}, n+".csv", "x\n")
		if rec := do(t, h, http.MethodPost, "/api/v1/datasets", body, ct); rec.Code != http.StatusCreated {
			t.Fatalf("seed %s: %d %s", n, rec.Code, rec.Body.String())
		}
	}
	rec := do(t, h, http.MethodGet, "/api/v1/datasets?workspace_id="+ws.String()+"&page=1&page_size=2", nil, "")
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
	svc := NewService(newFakeRepo(), newFakeStorage(), 1<<20)
	h := newTestRouter(svc)
	rec := do(t, h, http.MethodGet, "/api/v1/datasets", nil, "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestHTTPGetNotFound(t *testing.T) {
	svc := NewService(newFakeRepo(), newFakeStorage(), 1<<20)
	h := newTestRouter(svc)
	rec := do(t, h, http.MethodGet, "/api/v1/datasets/00000000-0000-0000-0000-000000000000", nil, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestHTTPDelete(t *testing.T) {
	svc := NewService(newFakeRepo(), newFakeStorage(), 1<<20)
	h := newTestRouter(svc)
	ws := uuid.New()
	body, ct := multipartUpload(t, map[string]string{"workspace_id": ws.String(), "name": "Del"}, "del.csv", "x\n")
	rec := do(t, h, http.MethodPost, "/api/v1/datasets", body, ct)
	id := dataField(t, rec)["id"].(string)

	rec = do(t, h, http.MethodDelete, "/api/v1/datasets/"+id, nil, "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d, want 204", rec.Code)
	}
	// subsequent get → 404
	rec = do(t, h, http.MethodGet, "/api/v1/datasets/"+id, nil, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("get after delete = %d, want 404", rec.Code)
	}
}

func TestHTTPStatsAndValidation(t *testing.T) {
	svc := NewService(newFakeRepo(), newFakeStorage(), 1<<20)
	h := newTestRouter(svc)
	ws := uuid.New()
	body, ct := multipartUpload(t, map[string]string{"workspace_id": ws.String(), "name": "Stat"}, "stat.csv", "a,b\n1,2\n3,4\n")
	rec := do(t, h, http.MethodPost, "/api/v1/datasets", body, ct)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body.String())
	}
	id := dataField(t, rec)["id"].(string)

	// stats
	rec = do(t, h, http.MethodGet, "/api/v1/datasets/"+id+"/stats", nil, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("stats status = %d, want 200\n%s", rec.Code, rec.Body.String())
	}
	stats := dataField(t, rec)["statistics"].(map[string]any)
	if stats["row_count"] == nil {
		t.Error("statistics.row_count missing")
	}

	// validation
	rec = do(t, h, http.MethodGet, "/api/v1/datasets/"+id+"/validation", nil, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("validation status = %d, want 200", rec.Code)
	}
	val := dataField(t, rec)["validation"].(map[string]any)
	if val["passed"] != true {
		t.Errorf("validation.passed = %v, want true", val["passed"])
	}
}

func TestHTTPValidateFailedDataset(t *testing.T) {
	svc := NewService(newFakeRepo(), newFakeStorage(), 1<<20)
	h := newTestRouter(svc)
	ws := uuid.New()
	body, ct := multipartUpload(t, map[string]string{"workspace_id": ws.String(), "name": "Bad"}, "bad.csv", "a,a\n1,2\n")
	rec := do(t, h, http.MethodPost, "/api/v1/datasets", body, ct)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body.String())
	}
	if dataField(t, rec)["status"] != string(StatusFailed) {
		t.Errorf("status = %v, want failed", dataField(t, rec)["status"])
	}
	id := dataField(t, rec)["id"].(string)
	rec = do(t, h, http.MethodGet, "/api/v1/datasets/"+id+"/validation", nil, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("validation status = %d", rec.Code)
	}
	val := dataField(t, rec)["validation"].(map[string]any)
	if val["passed"] != false {
		t.Errorf("validation.passed = %v, want false", val["passed"])
	}
}

func TestHTTPCreateListGetVersion(t *testing.T) {
	svc := NewService(newFakeRepo(), newFakeStorage(), 1<<20)
	svc.SetVersionRepository(newFakeVersionRepo())
	h := newTestRouter(svc)
	ws := uuid.New()
	body, ct := multipartUpload(t, map[string]string{"workspace_id": ws.String(), "name": "Ver"}, "ver.csv", "a,b\n1,2\n3,4\n")
	rec := do(t, h, http.MethodPost, "/api/v1/datasets", body, ct)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body.String())
	}
	id := dataField(t, rec)["id"].(string)

	// create version
	rec = do(t, h, http.MethodPost, "/api/v1/datasets/"+id+"/versions", nil, "")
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
	rec = do(t, h, http.MethodGet, "/api/v1/datasets/"+id+"/versions", nil, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list versions: %d", rec.Code)
	}
	var lbody struct {
		Data []map[string]any
	}
	json.Unmarshal(rec.Body.Bytes(), &lbody)
	if len(lbody.Data) != 1 {
		t.Errorf("versions len = %d, want 1", len(lbody.Data))
	}

	// get version by id
	rec = do(t, h, http.MethodGet, "/api/v1/datasets/"+id+"/versions/"+verID, nil, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get version: %d", rec.Code)
	}
	if dataField(t, rec)["version_number"].(float64) != 1 {
		t.Errorf("get version number mismatch")
	}
}

func TestHTTPCreateVersionNotValidated(t *testing.T) {
	repo := newFakeRepo()
	st := newFakeStorage()
	svc := NewService(repo, st, 1<<20)
	svc.SetVersionRepository(newFakeVersionRepo())
	// Bypass the HTTP upload auto-validate by creating a dataset directly via
	// the service (status uploaded, not validated).
	ws := uuid.New()
	d, err := svc.Upload(context.Background(), UploadInput{WorkspaceID: ws, Name: "NV"}, "nv.csv", bytes.NewReader([]byte("a\n1\n")))
	if err != nil {
		t.Fatalf("upload: %v", err)
	}
	h := newTestRouter(svc)
	rec := do(t, h, http.MethodPost, "/api/v1/datasets/"+d.ID.String()+"/versions", nil, "")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("create version for unvalidated: %d, want 422\n%s", rec.Code, rec.Body.String())
	}
}
