package model_registry

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/experiment"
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

func newHTTPSvc(exps *fakeExperimentGetter) *Service {
	svc := NewService(newFakeRepo())
	svc.SetExperimentGetter(exps)
	return svc
}

func TestHTTPRegisterAndGet(t *testing.T) {
	exps := &fakeExperimentGetter{items: map[uuid.UUID]*experiment.Experiment{}}
	svc := newHTTPSvc(exps)
	h := newTestRouter(svc)
	ws := uuid.New()
	exp := succeededExperiment(ws)
	exps.add(exp)

	rec := do(t, h, http.MethodPost, "/api/v1/models", map[string]any{
		"workspace_id": ws.String(), "name": "churn-model", "experiment_id": exp.ID.String(),
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("register: %d %s", rec.Code, rec.Body.String())
	}
	d := dataField(t, rec)
	if d["version"] != float64(1) {
		t.Errorf("version = %v, want 1", d["version"])
	}
	if d["stage"] != string(StageCandidate) {
		t.Errorf("stage = %v, want candidate", d["stage"])
	}
	id := d["id"].(string)

	rec = do(t, h, http.MethodGet, "/api/v1/models/"+id, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get: %d %s", rec.Code, rec.Body.String())
	}
}

func TestHTTPRegisterRejectsUnsucceededExperiment(t *testing.T) {
	exps := &fakeExperimentGetter{items: map[uuid.UUID]*experiment.Experiment{}}
	svc := newHTTPSvc(exps)
	h := newTestRouter(svc)
	ws := uuid.New()
	exp := succeededExperiment(ws)
	exp.Status = experiment.StatusFailed
	exps.add(exp)

	rec := do(t, h, http.MethodPost, "/api/v1/models", map[string]any{
		"workspace_id": ws.String(), "name": "m", "experiment_id": exp.ID.String(),
	})
	if rec.Code != http.StatusUnprocessableEntity && rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 4xx\n%s", rec.Code, rec.Body.String())
	}
}

func TestHTTPGetNotFound(t *testing.T) {
	svc := newHTTPSvc(&fakeExperimentGetter{items: map[uuid.UUID]*experiment.Experiment{}})
	h := newTestRouter(svc)
	rec := do(t, h, http.MethodGet, "/api/v1/models/00000000-0000-0000-0000-000000000000", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestHTTPListRequiresWorkspace(t *testing.T) {
	svc := newHTTPSvc(&fakeExperimentGetter{items: map[uuid.UUID]*experiment.Experiment{}})
	h := newTestRouter(svc)
	rec := do(t, h, http.MethodGet, "/api/v1/models", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestHTTPList(t *testing.T) {
	exps := &fakeExperimentGetter{items: map[uuid.UUID]*experiment.Experiment{}}
	svc := newHTTPSvc(exps)
	h := newTestRouter(svc)
	ws := uuid.New()
	for i := 0; i < 3; i++ {
		exp := succeededExperiment(ws)
		exps.add(exp)
		rec := do(t, h, http.MethodPost, "/api/v1/models", map[string]any{
			"workspace_id": ws.String(), "name": "m", "experiment_id": exp.ID.String(),
		})
		if rec.Code != http.StatusCreated {
			t.Fatalf("seed: %d %s", rec.Code, rec.Body.String())
		}
	}
	rec := do(t, h, http.MethodGet, "/api/v1/models?workspace_id="+ws.String(), nil)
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
	if body.Page.TotalItems != 3 || len(body.Data) != 3 {
		t.Errorf("total=%d len=%d, want 3/3", body.Page.TotalItems, len(body.Data))
	}
}

func TestHTTPLineage(t *testing.T) {
	exps := &fakeExperimentGetter{items: map[uuid.UUID]*experiment.Experiment{}}
	svc := newHTTPSvc(exps)
	h := newTestRouter(svc)
	ws := uuid.New()
	exp := succeededExperiment(ws)
	exps.add(exp)
	rec := do(t, h, http.MethodPost, "/api/v1/models", map[string]any{
		"workspace_id": ws.String(), "name": "m", "experiment_id": exp.ID.String(),
	})
	id := dataField(t, rec)["id"].(string)

	rec = do(t, h, http.MethodGet, "/api/v1/models/"+id+"/lineage", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("lineage: %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Data struct {
			Model      map[string]any `json:"model"`
			Experiment map[string]any `json:"experiment"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Data.Model["id"] != id {
		t.Errorf("lineage model id mismatch")
	}
	if body.Data.Experiment["id"] != exp.ID.String() {
		t.Errorf("lineage experiment id mismatch: %+v", body.Data.Experiment)
	}
}
