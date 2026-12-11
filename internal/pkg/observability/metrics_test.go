package observability_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/aiforge/aiforge/internal/pkg/observability"
)

func TestMetricsExposesCounterAndHistogram(t *testing.T) {
	m := observability.NewMetrics()

	// Inner handler returns 200; metrics middleware records it.
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "ok")
	})
	wrapped := m.Middleware()(inner)

	// Drive two requests so counters increment.
	for i := 0; i < 2; i++ {
		rec := httptest.NewRecorder()
		wrapped.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/foo", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d", rec.Code)
		}
	}

	// /metrics handler must expose the counter and histogram.
	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("/metrics status = %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "http_requests_total") {
		t.Errorf("body missing http_requests_total\n%s", body)
	}
	if !strings.Contains(body, "http_request_duration_seconds") {
		t.Errorf("body missing http_request_duration_seconds\n%s", body)
	}
	if !strings.Contains(body, "http_inflight_requests") {
		t.Errorf("body missing http_inflight_requests\n%s", body)
	}
	if !strings.Contains(body, "status=\"OK\"") {
		t.Errorf("body missing status=OK label\n%s", body)
	}
}

// The route label must collapse to the chi route pattern. Reading it before the
// inner handler ran would yield the raw path, minting one time series per UUID.
func TestMetricsRouteLabelUsesChiPattern(t *testing.T) {
	m := observability.NewMetrics()

	r := chi.NewRouter()
	r.Use(m.Middleware())
	r.Get("/api/v1/deployments/{id}/drift", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	for _, id := range []string{
		"11111111-1111-1111-1111-111111111111",
		"22222222-2222-2222-2222-222222222222",
	} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/deployments/"+id+"/drift", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d", rec.Code)
		}
	}

	body := scrape(t, m)
	if !strings.Contains(body, `route="/api/v1/deployments/{id}/drift"`) {
		t.Errorf("route label is not the chi pattern\n%s", body)
	}
	if strings.Contains(body, "11111111-1111-1111-1111-111111111111") {
		t.Error("a request UUID leaked into a metric label: unbounded cardinality")
	}
}

// A request that matches no route must not mint a label value from its path,
// otherwise anyone can grow the registry by requesting URLs that do not exist.
func TestMetricsRouteLabelUnmatched(t *testing.T) {
	m := observability.NewMetrics()

	r := chi.NewRouter()
	r.Use(m.Middleware())
	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {})

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/wp-admin/setup.php", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}

	body := scrape(t, m)
	if !strings.Contains(body, `route="unmatched"`) {
		t.Errorf(`missing route="unmatched"`+"\n%s", body)
	}
	if strings.Contains(body, "wp-admin") {
		t.Error("an unmatched request path leaked into a metric label")
	}
}

func scrape(t *testing.T, m *observability.Metrics) string {
	t.Helper()
	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("/metrics status = %d", rec.Code)
	}
	return rec.Body.String()
}

func TestPredictionMetricsExposed(t *testing.T) {
	m := observability.NewMetrics()

	// A success and an error observation for the same deployment.
	m.Prediction().Observe("dep-1", "cap-1", "success", 120*time.Millisecond)
	m.Prediction().Observe("dep-1", "cap-1", "error", 0)

	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("/metrics status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"prediction_requests_total",
		"prediction_errors_total",
		"prediction_latency_seconds",
		"deployment_id=\"dep-1\"",
		"capability_id=\"cap-1\"",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %q\n%s", want, body)
		}
	}
	// The success observation must not inflate the error counter.
	if !strings.Contains(body, `prediction_errors_total{capability_id="cap-1",deployment_id="dep-1",status="error"} 1`) {
		t.Errorf("error counter not exactly 1 for status=error\n%s", body)
	}
}
