package monitoring

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestListAlertsParsesAndFilters(t *testing.T) {
	var gotFilter string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2/alerts" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		gotFilter = r.URL.Query().Get("filter")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[
			{
				"labels": {"alertname":"PredictionHighErrorRate","severity":"critical","deployment_id":"dep-1"},
				"annotations": {"summary":"error rate above threshold"},
				"startsAt": "2026-07-09T10:00:00Z",
				"status": {"state":"active"},
				"fingerprint": "abc123"
			}
		]`))
	}))
	defer srv.Close()

	c := NewAlertmanagerClient(srv.URL)
	alerts, err := c.ListAlerts(context.Background(), "dep-1")
	if err != nil {
		t.Fatalf("ListAlerts error: %v", err)
	}
	if gotFilter != `deployment_id="dep-1"` {
		t.Errorf("filter = %q", gotFilter)
	}
	if len(alerts) != 1 {
		t.Fatalf("got %d alerts, want 1", len(alerts))
	}
	a := alerts[0]
	if a.Name != "PredictionHighErrorRate" || a.Severity != "critical" || a.DeploymentID != "dep-1" ||
		a.State != "active" || a.Summary != "error rate above threshold" || a.Fingerprint != "abc123" {
		t.Errorf("unexpected alert: %+v", a)
	}
}

func TestListAlertsNoFilterWhenDeploymentIDEmpty(t *testing.T) {
	var gotFilter, hadFilter string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		gotFilter = q.Get("filter")
		if _, ok := q["filter"]; ok {
			hadFilter = "present"
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()

	c := NewAlertmanagerClient(srv.URL)
	alerts, err := c.ListAlerts(context.Background(), "")
	if err != nil {
		t.Fatalf("ListAlerts error: %v", err)
	}
	if hadFilter != "" || gotFilter != "" {
		t.Errorf("expected no filter param, got %q", gotFilter)
	}
	if len(alerts) != 0 {
		t.Errorf("expected empty list, got %+v", alerts)
	}
}

func TestListAlertsUnconfiguredReturnsUnavailable(t *testing.T) {
	c := NewAlertmanagerClient("")
	_, err := c.ListAlerts(context.Background(), "")
	if err != ErrMonitoringUnavailable {
		t.Fatalf("got %v, want ErrMonitoringUnavailable", err)
	}
}

func TestListAlertsNonOKStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()

	c := NewAlertmanagerClient(srv.URL)
	_, err := c.ListAlerts(context.Background(), "")
	if err == nil {
		t.Fatal("expected error for 502 response")
	}
}
