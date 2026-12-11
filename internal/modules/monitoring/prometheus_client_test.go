package monitoring

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func rangeResponse(pairs [][2]string) string {
	values := ""
	for i, p := range pairs {
		if i > 0 {
			values += ","
		}
		values += fmt.Sprintf(`[%s,"%s"]`, p[0], p[1])
	}
	return fmt.Sprintf(`{"status":"success","data":{"resultType":"matrix","result":[{"metric":{},"values":[%s]}]}}`, values)
}

func TestQueryRangeParsesValues(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/query_range" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		q := r.URL.Query()
		if q.Get("query") == "" || q.Get("start") == "" || q.Get("end") == "" || q.Get("step") == "" {
			t.Errorf("missing query params: %v", q)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(rangeResponse([][2]string{{"1000", "1.5"}, {"1030", "2.25"}})))
	}))
	defer srv.Close()

	c := NewPrometheusClient(srv.URL)
	samples, err := c.QueryRange(context.Background(), `sum(rate(x[5m]))`,
		time.Unix(1000, 0), time.Unix(1030, 0), 30*time.Second)
	if err != nil {
		t.Fatalf("QueryRange error: %v", err)
	}
	if len(samples) != 2 {
		t.Fatalf("got %d samples, want 2", len(samples))
	}
	if samples[0].Value != 1.5 || samples[1].Value != 2.25 {
		t.Errorf("unexpected values: %+v", samples)
	}
	if !samples[0].Timestamp.Equal(time.Unix(1000, 0).UTC()) {
		t.Errorf("timestamp mismatch: %v", samples[0].Timestamp)
	}
}

func TestQueryRangeNaNBecomesZero(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(rangeResponse([][2]string{{"1000", "NaN"}})))
	}))
	defer srv.Close()

	c := NewPrometheusClient(srv.URL)
	samples, err := c.QueryRange(context.Background(), "q", time.Unix(1000, 0), time.Unix(1000, 0), time.Second)
	if err != nil {
		t.Fatalf("QueryRange error: %v", err)
	}
	if len(samples) != 1 || samples[0].Value != 0 {
		t.Fatalf("expected NaN normalized to 0, got %+v", samples)
	}
}

func TestQueryRangeEmptyResult(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"matrix","result":[]}}`))
	}))
	defer srv.Close()

	c := NewPrometheusClient(srv.URL)
	samples, err := c.QueryRange(context.Background(), "q", time.Unix(0, 0), time.Unix(60, 0), time.Second)
	if err != nil {
		t.Fatalf("QueryRange error: %v", err)
	}
	if samples == nil || len(samples) != 0 {
		t.Fatalf("expected empty non-nil slice, got %+v", samples)
	}
}

func TestQueryRangeUnconfiguredReturnsUnavailable(t *testing.T) {
	c := NewPrometheusClient("")
	_, err := c.QueryRange(context.Background(), "q", time.Unix(0, 0), time.Unix(60, 0), time.Second)
	if err != ErrMonitoringUnavailable {
		t.Fatalf("got %v, want ErrMonitoringUnavailable", err)
	}
}

func TestQueryRangePrometheusError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"error","errorType":"bad_data","error":"invalid query"}`))
	}))
	defer srv.Close()

	c := NewPrometheusClient(srv.URL)
	_, err := c.QueryRange(context.Background(), "q", time.Unix(0, 0), time.Unix(60, 0), time.Second)
	if err == nil {
		t.Fatal("expected error for status=error response")
	}
}

func TestQueryRangeNonOKStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("boom"))
	}))
	defer srv.Close()

	c := NewPrometheusClient(srv.URL)
	_, err := c.QueryRange(context.Background(), "q", time.Unix(0, 0), time.Unix(60, 0), time.Second)
	if err == nil {
		t.Fatal("expected error for 500 response")
	}
}
