package monitoring

import (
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

func TestHTTPMetricsUnavailable(t *testing.T) {
	svc := NewService(nil, nil, "", "")
	h := newTestRouter(svc)
	rec := do(t, h, http.MethodGet, "/api/v1/deployments/"+uuid.New().String()+"/metrics")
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

func TestHTTPMetricsInvalidID(t *testing.T) {
	svc := NewService(nil, nil, "", "")
	h := newTestRouter(svc)
	rec := do(t, h, http.MethodGet, "/api/v1/deployments/not-a-uuid/metrics")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestHTTPMetricsInvalidRange(t *testing.T) {
	srv := promMock(t)
	defer srv.Close()
	svc := NewService(NewPrometheusClient(srv.URL), nil, "", "")
	h := newTestRouter(svc)
	rec := do(t, h, http.MethodGet, "/api/v1/deployments/"+uuid.New().String()+"/metrics?range=not-a-duration")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	}
}

func TestHTTPMetricsSuccess(t *testing.T) {
	srv := promMock(t)
	defer srv.Close()
	svc := NewService(NewPrometheusClient(srv.URL), nil, "", "")
	h := newTestRouter(svc)
	id := uuid.New().String()
	rec := do(t, h, http.MethodGet, "/api/v1/deployments/"+id+"/metrics?range=30m")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Data DeploymentMetrics `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Data.DeploymentID != id {
		t.Errorf("deployment_id = %q, want %q", body.Data.DeploymentID, id)
	}
	if body.Data.RequestRate != 5 {
		t.Errorf("request_rate = %v, want 5", body.Data.RequestRate)
	}
}

func TestHTTPAlertsScoped(t *testing.T) {
	var gotFilter string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotFilter = r.URL.Query().Get("filter")
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	svc := NewService(nil, NewAlertmanagerClient(srv.URL), "", "")
	h := newTestRouter(svc)
	id := uuid.New().String()
	rec := do(t, h, http.MethodGet, "/api/v1/deployments/"+id+"/alerts")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if gotFilter != `deployment_id="`+id+`"` {
		t.Errorf("filter = %q", gotFilter)
	}
	var body struct {
		Data []Alert `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body.Data == nil {
		t.Error("expected empty array, not null, for data")
	}
}

func TestHTTPAllAlerts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("filter") != "" {
			t.Errorf("expected no filter on /monitoring/alerts, got %q", r.URL.Query().Get("filter"))
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	svc := NewService(nil, NewAlertmanagerClient(srv.URL), "", "")
	h := newTestRouter(svc)
	rec := do(t, h, http.MethodGet, "/api/v1/monitoring/alerts")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
}

func TestHTTPAlertsUnavailable(t *testing.T) {
	svc := NewService(nil, nil, "", "")
	h := newTestRouter(svc)
	rec := do(t, h, http.MethodGet, "/api/v1/deployments/"+uuid.New().String()+"/alerts")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
}
