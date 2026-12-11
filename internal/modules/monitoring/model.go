package monitoring

import "time"

// MetricPoint is one timestamped sample across the headline series, aligned
// across request rate, error rate, and p95 latency so a chart can plot all
// three off a single array.
type MetricPoint struct {
	Timestamp   time.Time `json:"timestamp"`
	RequestRate float64   `json:"request_rate"`
	ErrorRate   float64   `json:"error_rate"`
	LatencyP95  float64   `json:"latency_p95_ms"`
}

// DeploymentMetrics is the P-108 metrics response for one deployment: a
// headline (latest-point) snapshot for stat tiles, plus a time series for
// the chart. Latency fields are milliseconds; ErrorRate/RequestRate are
// dimensionless [0,1] and requests/sec respectively.
type DeploymentMetrics struct {
	DeploymentID string        `json:"deployment_id"`
	Window       string        `json:"window"`
	RequestRate  float64       `json:"request_rate"`
	ErrorRate    float64       `json:"error_rate"`
	LatencyP50   float64       `json:"latency_p50_ms"`
	LatencyP95   float64       `json:"latency_p95_ms"`
	LatencyP99   float64       `json:"latency_p99_ms"`
	Series       []MetricPoint `json:"series"`
	GrafanaURL   string        `json:"grafana_url,omitempty"`
}

// Alert is a simplified, UI-facing view of an Alertmanager alert (P-072).
type Alert struct {
	Fingerprint  string    `json:"fingerprint"`
	Name         string    `json:"name"`
	Severity     string    `json:"severity"`
	DeploymentID string    `json:"deployment_id,omitempty"`
	State        string    `json:"state"`
	Summary      string    `json:"summary,omitempty"`
	StartsAt     time.Time `json:"starts_at"`
}
