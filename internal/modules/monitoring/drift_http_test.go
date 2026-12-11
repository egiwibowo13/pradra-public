package monitoring

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func newDriftRouter(svc *DriftService) http.Handler {
	r := chi.NewRouter()
	r.Route("/api/v1", func(r chi.Router) {
		MountDriftRoutes(r, svc)
	})
	return r
}

func decodeRun(t *testing.T, rec *httptest.ResponseRecorder) *DriftRun {
	t.Helper()
	var body struct {
		Data *DriftRun `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v; body=%s", err, rec.Body.String())
	}
	return body.Data
}

func TestDriftHTTP_TriggerRunReturns201(t *testing.T) {
	h := newDriftHarness(t, 10)
	h.samples.samples = inDistributionSamples(200)
	router := newDriftRouter(h.svc)

	rec := do(t, router, http.MethodPost, "/api/v1/deployments/"+h.dep.ID.String()+"/drift-runs")
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body=%s", rec.Code, rec.Body.String())
	}
	run := decodeRun(t, rec)
	if run.Status != RunSucceeded {
		t.Errorf("status = %q, want succeeded", run.Status)
	}
	if run.DeploymentID != h.dep.ID {
		t.Errorf("deployment_id = %s, want %s", run.DeploymentID, h.dep.ID)
	}
}

// A malformed id must be rejected at the boundary, before it reaches the repo.
func TestDriftHTTP_InvalidUUID(t *testing.T) {
	h := newDriftHarness(t, 10)
	router := newDriftRouter(h.svc)

	for _, target := range []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/v1/deployments/not-a-uuid/drift-runs"},
		{http.MethodGet, "/api/v1/deployments/not-a-uuid/drift-runs"},
		{http.MethodGet, "/api/v1/deployments/not-a-uuid/drift"},
	} {
		rec := do(t, router, target.method, target.path)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s %s: status = %d, want 400", target.method, target.path, rec.Code)
		}
	}
}

func TestDriftHTTP_ListRunsPaginates(t *testing.T) {
	h := newDriftHarness(t, 10)
	h.samples.samples = inDistributionSamples(200)
	for i := 0; i < 3; i++ {
		if _, err := h.svc.Run(context.Background(), h.dep.ID); err != nil {
			t.Fatalf("Run: %v", err)
		}
	}
	router := newDriftRouter(h.svc)

	rec := do(t, router, http.MethodGet, "/api/v1/deployments/"+h.dep.ID.String()+"/drift-runs?page=1&page_size=20")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Data []*DriftRun `json:"data"`
		Page struct {
			Number     int `json:"number"`
			Size       int `json:"size"`
			TotalItems int `json:"total_items"`
			TotalPages int `json:"total_pages"`
		} `json:"page"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Data) != 3 || body.Page.TotalItems != 3 {
		t.Errorf("data = %d items, total = %d, want 3/3", len(body.Data), body.Page.TotalItems)
	}
	if body.Page.TotalPages != 1 || body.Page.Number != 1 || body.Page.Size != 20 {
		t.Errorf("page = %+v, want number 1, size 20, 1 page", body.Page)
	}
}

func TestDriftHTTP_LatestRunNotFound(t *testing.T) {
	h := newDriftHarness(t, 10)
	router := newDriftRouter(h.svc)

	rec := do(t, router, http.MethodGet, "/api/v1/deployments/"+h.dep.ID.String()+"/drift")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body=%s", rec.Code, rec.Body.String())
	}
}

func TestDriftHTTP_LatestRun(t *testing.T) {
	h := newDriftHarness(t, 10)
	h.samples.samples = inDistributionSamples(200)
	if _, err := h.svc.Run(context.Background(), h.dep.ID); err != nil {
		t.Fatalf("Run: %v", err)
	}
	router := newDriftRouter(h.svc)

	rec := do(t, router, http.MethodGet, "/api/v1/deployments/"+h.dep.ID.String()+"/drift")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	run := decodeRun(t, rec)
	if run.Status != RunSucceeded {
		t.Errorf("status = %q, want succeeded", run.Status)
	}
	if run.WindowEnd.Sub(run.WindowStart) != time.Hour {
		t.Errorf("window = %v, want 1h", run.WindowEnd.Sub(run.WindowStart))
	}
}

// Without object storage the module still mounts; the endpoints answer 503
// rather than the control plane failing to boot.
func TestDriftHTTP_UnavailableWhenNotWired(t *testing.T) {
	svc := NewDriftService(newFakeDriftRepo(), time.Hour, 10)
	router := newDriftRouter(svc)

	rec := do(t, router, http.MethodPost, "/api/v1/deployments/"+uuid.New().String()+"/drift-runs")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503; body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Error.Code != "MONITORING_UNAVAILABLE" {
		t.Errorf("error code = %q, want MONITORING_UNAVAILABLE", body.Error.Code)
	}
}
