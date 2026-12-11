package monitoring

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// PrometheusClient runs fixed, parameterized range queries against the
// Prometheus HTTP API. It never accepts caller-supplied PromQL from outside
// this package — see Service, which builds every query string.
type PrometheusClient struct {
	baseURL string
	client  *http.Client
}

// NewPrometheusClient builds a client against baseURL (e.g.
// http://localhost:9090). An empty baseURL is valid — QueryRange then
// returns ErrMonitoringUnavailable instead of attempting a request.
func NewPrometheusClient(baseURL string) *PrometheusClient {
	return &PrometheusClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		client:  &http.Client{Timeout: 10 * time.Second},
	}
}

// Sample is one (timestamp, value) point from a Prometheus range query.
type Sample struct {
	Timestamp time.Time
	Value     float64
}

type promRangeResponse struct {
	Status string `json:"status"`
	Data   struct {
		ResultType string `json:"resultType"`
		Result     []struct {
			Metric map[string]string `json:"metric"`
			Values [][2]any          `json:"values"`
		} `json:"result"`
	} `json:"data"`
	ErrorType string `json:"errorType"`
	Error     string `json:"error"`
}

// QueryRange runs a range query over [start, end] at the given step and
// returns the first result series. Callers always aggregate to a single
// series (e.g. `sum(...)` with no `by`), so a second series would indicate a
// query bug, not a case to handle. No data in range returns an empty,
// non-nil slice rather than an error.
func (c *PrometheusClient) QueryRange(ctx context.Context, query string, start, end time.Time, step time.Duration) ([]Sample, error) {
	if c.baseURL == "" {
		return nil, ErrMonitoringUnavailable
	}
	q := url.Values{}
	q.Set("query", query)
	q.Set("start", formatTimestamp(start))
	q.Set("end", formatTimestamp(end))
	q.Set("step", strconv.FormatFloat(step.Seconds(), 'f', -1, 64))

	reqURL := c.baseURL + "/api/v1/query_range?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("monitoring: call prometheus: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("prometheus returned status %d: %s", resp.StatusCode, string(body))
	}
	var out promRangeResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("monitoring: decode prometheus response: %w", err)
	}
	if out.Status != "success" {
		return nil, fmt.Errorf("prometheus query failed: %s: %s", out.ErrorType, out.Error)
	}
	if len(out.Data.Result) == 0 {
		return []Sample{}, nil
	}

	values := out.Data.Result[0].Values
	samples := make([]Sample, 0, len(values))
	for _, v := range values {
		s, ok := parseSamplePair(v)
		if !ok {
			continue // skip a malformed point rather than fail the whole series
		}
		samples = append(samples, s)
	}
	return samples, nil
}

func formatTimestamp(t time.Time) string {
	return strconv.FormatFloat(float64(t.Unix()), 'f', -1, 64)
}

// parseSamplePair decodes a Prometheus [timestamp, "value"] pair. The value
// is a JSON string (Prometheus avoids float encoding precision loss) and can
// be "NaN" — e.g. histogram_quantile on a step with no samples yet — which
// is rendered as 0 rather than dropped, so chart series stay a fixed length.
func parseSamplePair(v [2]any) (Sample, bool) {
	tsFloat, ok := v[0].(float64)
	if !ok {
		return Sample{}, false
	}
	valStr, ok := v[1].(string)
	if !ok {
		return Sample{}, false
	}
	ts := time.UnixMilli(int64(tsFloat * 1000)).UTC()
	val, err := strconv.ParseFloat(valStr, 64)
	if err != nil || math.IsNaN(val) || math.IsInf(val, 0) {
		val = 0
	}
	return Sample{Timestamp: ts, Value: val}, true
}
