package monitoring

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMergeSeriesAlignsByTimestamp(t *testing.T) {
	t0 := time.Unix(1000, 0).UTC()
	t1 := time.Unix(1030, 0).UTC()
	req := []Sample{{Timestamp: t0, Value: 10}, {Timestamp: t1, Value: 12}}
	errs := []Sample{{Timestamp: t0, Value: 0.1}, {Timestamp: t1, Value: 0.2}}
	lat := []Sample{{Timestamp: t0, Value: 0.05}, {Timestamp: t1, Value: 0.08}} // seconds

	points := mergeSeries(req, errs, lat)
	if len(points) != 2 {
		t.Fatalf("got %d points, want 2", len(points))
	}
	if points[0].RequestRate != 10 || points[0].ErrorRate != 0.1 || points[0].LatencyP95 != 50 {
		t.Errorf("point 0 = %+v", points[0])
	}
	if points[1].RequestRate != 12 || points[1].ErrorRate != 0.2 || points[1].LatencyP95 != 80 {
		t.Errorf("point 1 = %+v", points[1])
	}
}

func TestMergeSeriesEmptyWhenAllEmpty(t *testing.T) {
	points := mergeSeries(nil, nil, nil)
	if points == nil || len(points) != 0 {
		t.Fatalf("expected empty non-nil slice, got %+v", points)
	}
}

func TestMergeSeriesFallsBackWhenRequestRateMissing(t *testing.T) {
	t0 := time.Unix(1000, 0).UTC()
	// A deployment can have errors without a matching request_rate point only
	// in pathological cases; more realistically this covers "request_rate
	// series empty, error_rate has data" falling back to the error series as
	// the timeline anchor.
	errs := []Sample{{Timestamp: t0, Value: 1}}
	points := mergeSeries(nil, errs, nil)
	if len(points) != 1 || points[0].ErrorRate != 1 {
		t.Fatalf("unexpected points: %+v", points)
	}
}

func TestStepForFloorsAtFifteenSeconds(t *testing.T) {
	if got := stepFor(time.Minute); got != 15*time.Second {
		t.Errorf("stepFor(1m) = %v, want 15s floor", got)
	}
	if got := stepFor(4 * time.Hour); got != 2*time.Minute {
		t.Errorf("stepFor(4h) = %v, want 2m (4h/120)", got)
	}
}

func TestLastValue(t *testing.T) {
	if v := lastValue(nil); v != 0 {
		t.Errorf("lastValue(nil) = %v, want 0", v)
	}
	if v := lastValue([]Sample{{Value: 1}, {Value: 2}}); v != 2 {
		t.Errorf("lastValue = %v, want 2", v)
	}
}

// promMock returns a query-aware Prometheus stub: the response value depends
// on which of the 5 fixed queries Service.Metrics issues, so the test can
// assert each field landed in the right place (including the seconds→ms
// latency conversion).
func promMock(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("query")
		var val string
		switch {
		case strings.Contains(q, "prediction_errors_total"):
			val = "0.02"
		case strings.Contains(q, "histogram_quantile(0.5,"):
			val = "0.1" // 100ms
		case strings.Contains(q, "histogram_quantile(0.95,"):
			val = "0.2" // 200ms
		case strings.Contains(q, "histogram_quantile(0.99,"):
			val = "0.3" // 300ms
		default:
			val = "5" // request_rate
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(rangeResponse([][2]string{{"1000", val}})))
	}))
}

func TestServiceMetricsEndToEnd(t *testing.T) {
	srv := promMock(t)
	defer srv.Close()

	svc := NewService(NewPrometheusClient(srv.URL), NewAlertmanagerClient(""), "http://grafana.local", "aiforge-prediction-ops")
	m, err := svc.Metrics(context.Background(), "dep-1", time.Hour)
	if err != nil {
		t.Fatalf("Metrics error: %v", err)
	}
	if m.RequestRate != 5 {
		t.Errorf("RequestRate = %v, want 5", m.RequestRate)
	}
	if m.ErrorRate != 0.02 {
		t.Errorf("ErrorRate = %v, want 0.02", m.ErrorRate)
	}
	if m.LatencyP50 != 100 || m.LatencyP95 != 200 || m.LatencyP99 != 300 {
		t.Errorf("latencies = p50:%v p95:%v p99:%v, want 100/200/300", m.LatencyP50, m.LatencyP95, m.LatencyP99)
	}
	if len(m.Series) != 1 {
		t.Fatalf("series len = %d, want 1", len(m.Series))
	}
	wantGrafana := "http://grafana.local/d/aiforge-prediction-ops?var-deployment=dep-1"
	if m.GrafanaURL != wantGrafana {
		t.Errorf("GrafanaURL = %q, want %q", m.GrafanaURL, wantGrafana)
	}
}

func TestServiceMetricsUnconfigured(t *testing.T) {
	svc := NewService(nil, nil, "", "")
	_, err := svc.Metrics(context.Background(), "dep-1", time.Hour)
	if err != ErrMonitoringUnavailable {
		t.Fatalf("got %v, want ErrMonitoringUnavailable", err)
	}
}

func TestServiceMetricsDefaultsWindow(t *testing.T) {
	srv := promMock(t)
	defer srv.Close()
	svc := NewService(NewPrometheusClient(srv.URL), NewAlertmanagerClient(""), "", "")
	m, err := svc.Metrics(context.Background(), "dep-1", 0)
	if err != nil {
		t.Fatalf("Metrics error: %v", err)
	}
	if m.Window != defaultWindow.String() {
		t.Errorf("Window = %q, want default %q", m.Window, defaultWindow.String())
	}
	if m.GrafanaURL != "" {
		t.Errorf("expected no grafana_url when unconfigured, got %q", m.GrafanaURL)
	}
}

func TestServiceAlertsScopedAndAll(t *testing.T) {
	var gotFilter string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotFilter = r.URL.Query().Get("filter")
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()

	svc := NewService(nil, NewAlertmanagerClient(srv.URL), "", "")
	if _, err := svc.Alerts(context.Background(), "dep-1"); err != nil {
		t.Fatalf("Alerts error: %v", err)
	}
	if gotFilter != `deployment_id="dep-1"` {
		t.Errorf("Alerts filter = %q", gotFilter)
	}
	if _, err := svc.AllAlerts(context.Background()); err != nil {
		t.Fatalf("AllAlerts error: %v", err)
	}
	if gotFilter != "" {
		t.Errorf("AllAlerts filter = %q, want empty", gotFilter)
	}
}

func TestServiceAlertsUnconfigured(t *testing.T) {
	svc := NewService(nil, nil, "", "")
	if _, err := svc.Alerts(context.Background(), "dep-1"); err != ErrMonitoringUnavailable {
		t.Fatalf("Alerts got %v, want ErrMonitoringUnavailable", err)
	}
	if _, err := svc.AllAlerts(context.Background()); err != ErrMonitoringUnavailable {
		t.Fatalf("AllAlerts got %v, want ErrMonitoringUnavailable", err)
	}
}
