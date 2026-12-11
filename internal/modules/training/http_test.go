package training

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/aiforge/aiforge/internal/pkg/queue"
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

// newHTTPSvc builds a service backed by an in-process queue WITHOUT a running
// worker, so HTTP handlers don't asynchronously mutate state mid-test.
func newHTTPSvc(t *testing.T) *Service {
	t.Helper()
	r := newFakeRepo()
	q := queue.NewInProcess()
	svc := NewService(r, q, &recordingExecutor{delay: 1 * time.Hour}, "jobs")
	t.Cleanup(func() { _ = q.Close() })
	return svc
}

func TestHTTPSubmitAndGet(t *testing.T) {
	svc := newHTTPSvc(t)
	h := newTestRouter(svc)
	ws := uuid.New()
	fsv := uuid.New()
	rec := do(t, h, http.MethodPost, "/api/v1/jobs", map[string]any{
		"workspace_id":           ws.String(),
		"feature_set_version_id": fsv.String(),
		"algorithm":              "logistic_regression",
		"hyperparams":            map[string]any{"C": 1.0},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("submit: %d %s", rec.Code, rec.Body.String())
	}
	id := dataField(t, rec)["id"].(string)
	if dataField(t, rec)["status"] != string(StatusQueued) {
		t.Errorf("status = %v, want queued", dataField(t, rec)["status"])
	}
	rec = do(t, h, http.MethodGet, "/api/v1/jobs/"+id, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get: %d", rec.Code)
	}
}

func TestHTTPSubmitValidation(t *testing.T) {
	svc := newHTTPSvc(t)
	h := newTestRouter(svc)
	rec := do(t, h, http.MethodPost, "/api/v1/jobs", map[string]any{"algorithm": "x"})
	if rec.Code != http.StatusUnprocessableEntity && rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 4xx\n%s", rec.Code, rec.Body.String())
	}
}

func TestHTTPList(t *testing.T) {
	svc := newHTTPSvc(t)
	h := newTestRouter(svc)
	ws := uuid.New()
	for i := 0; i < 3; i++ {
		if rec := do(t, h, http.MethodPost, "/api/v1/jobs", map[string]any{
			"workspace_id": ws.String(), "feature_set_version_id": uuid.New().String(), "algorithm": "rf",
		}); rec.Code != http.StatusCreated {
			t.Fatalf("seed: %d %s", rec.Code, rec.Body.String())
		}
	}
	rec := do(t, h, http.MethodGet, "/api/v1/jobs?workspace_id="+ws.String()+"&page=1&page_size=2", nil)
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

func TestHTTPGetNotFound(t *testing.T) {
	svc := newHTTPSvc(t)
	h := newTestRouter(svc)
	rec := do(t, h, http.MethodGet, "/api/v1/jobs/00000000-0000-0000-0000-000000000000", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestHTTPCancel(t *testing.T) {
	svc := newHTTPSvc(t)
	h := newTestRouter(svc)
	ws := uuid.New()
	rec := do(t, h, http.MethodPost, "/api/v1/jobs", map[string]any{
		"workspace_id": ws.String(), "feature_set_version_id": uuid.New().String(), "algorithm": "rf",
	})
	id := dataField(t, rec)["id"].(string)
	rec = do(t, h, http.MethodPost, "/api/v1/jobs/"+id+"/cancel", nil)
	if rec.Code != http.StatusOK || dataField(t, rec)["status"] != string(StatusCancelled) {
		t.Fatalf("cancel: %d %s", rec.Code, rec.Body.String())
	}
}
