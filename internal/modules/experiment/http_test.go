package experiment

import (
	"context"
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

func do(t *testing.T, h http.Handler, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, target, nil)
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

func TestHTTPGetAndNotFound(t *testing.T) {
	svc := NewService(newFakeRepo())
	h := newTestRouter(svc)
	ws, job, fsv := uuid.New(), uuid.New(), uuid.New()
	e, err := svc.Create(context.Background(), CreateInput{WorkspaceID: ws, JobID: job, FeatureSetVersionID: fsv, Algorithm: "rf"})
	if err != nil {
		t.Fatalf("seed create: %v", err)
	}
	rec := do(t, h, http.MethodGet, "/api/v1/experiments/"+e.ID.String())
	if rec.Code != http.StatusOK {
		t.Fatalf("get: %d %s", rec.Code, rec.Body.String())
	}
	if dataField(t, rec)["algorithm"] != "rf" {
		t.Errorf("algorithm = %v, want rf", dataField(t, rec)["algorithm"])
	}
	rec = do(t, h, http.MethodGet, "/api/v1/experiments/00000000-0000-0000-0000-000000000000")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	rec = do(t, h, http.MethodGet, "/api/v1/experiments/not-a-uuid")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestHTTPListRequiresWorkspace(t *testing.T) {
	svc := NewService(newFakeRepo())
	h := newTestRouter(svc)
	rec := do(t, h, http.MethodGet, "/api/v1/experiments")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestHTTPListFilters(t *testing.T) {
	svc := NewService(newFakeRepo())
	h := newTestRouter(svc)
	ws := uuid.New()
	for _, algo := range []string{"rf", "rf", "gbm"} {
		if _, err := svc.Create(context.Background(), CreateInput{WorkspaceID: ws, JobID: uuid.New(), FeatureSetVersionID: uuid.New(), Algorithm: algo}); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	rec := do(t, h, http.MethodGet, "/api/v1/experiments?workspace_id="+ws.String())
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Data []map[string]any `json:"data"`
		Page struct {
			TotalItems int `json:"total_items"`
		} `json:"page"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Page.TotalItems != 3 || len(body.Data) != 3 {
		t.Errorf("total=%d len=%d, want 3/3", body.Page.TotalItems, len(body.Data))
	}
	rec = do(t, h, http.MethodGet, "/api/v1/experiments?workspace_id="+ws.String()+"&algorithm=gbm")
	json.Unmarshal(rec.Body.Bytes(), &body)
	if body.Page.TotalItems != 1 {
		t.Errorf("algorithm filter total=%d, want 1", body.Page.TotalItems)
	}
}

func TestHTTPCompare(t *testing.T) {
	svc := NewService(newFakeRepo())
	h := newTestRouter(svc)
	ws := uuid.New()
	a, err := svc.Create(context.Background(), CreateInput{WorkspaceID: ws, JobID: uuid.New(), FeatureSetVersionID: uuid.New(), Algorithm: "rf", Params: map[string]any{"n": 100}})
	if err != nil {
		t.Fatalf("seed a: %v", err)
	}
	b, err := svc.Create(context.Background(), CreateInput{WorkspaceID: ws, JobID: uuid.New(), FeatureSetVersionID: uuid.New(), Algorithm: "rf", Params: map[string]any{"n": 200}})
	if err != nil {
		t.Fatalf("seed b: %v", err)
	}
	rec := do(t, h, http.MethodGet, "/api/v1/experiments/compare?a="+a.ID.String()+"&b="+b.ID.String())
	if rec.Code != http.StatusOK {
		t.Fatalf("compare: %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Data CompareResult `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	found := false
	for _, d := range body.Data.ParamDiff {
		if d.Field == "n" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected param diff on n, got %+v", body.Data.ParamDiff)
	}
}

func TestHTTPCompareMissingParam(t *testing.T) {
	svc := NewService(newFakeRepo())
	h := newTestRouter(svc)
	rec := do(t, h, http.MethodGet, "/api/v1/experiments/compare?a="+uuid.New().String())
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}
