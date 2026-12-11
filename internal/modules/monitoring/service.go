package monitoring

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrMonitoringUnavailable is returned when the relevant backing service
// (Prometheus or Alertmanager) has no URL configured. The HTTP layer maps it
// to 503 MONITORING_UNAVAILABLE rather than crashing or returning stale data.
var ErrMonitoringUnavailable = errors.New("monitoring backend not configured")

const defaultWindow = time.Hour

// Service answers Monitoring UI queries by running fixed, parameterized
// PromQL/Alertmanager queries scoped to one deployment_id (docs/25 least
// privilege: the browser never supplies raw PromQL). Query shapes mirror
// P-070's notes and the P-072 alert rules so the UI matches Grafana/alerts.
type Service struct {
	prom                *PrometheusClient
	am                  *AlertmanagerClient
	grafanaURL          string
	grafanaDashboardUID string
}

// NewService wires the Prometheus/Alertmanager clients and the Grafana deep
// link. prom/am may be clients built from an empty base URL (or even nil) —
// Metrics/Alerts return ErrMonitoringUnavailable in that case rather than
// panicking, matching the nil-safe pattern used for storage/training-runtime.
func NewService(prom *PrometheusClient, am *AlertmanagerClient, grafanaURL, grafanaDashboardUID string) *Service {
	return &Service{prom: prom, am: am, grafanaURL: grafanaURL, grafanaDashboardUID: grafanaDashboardUID}
}

// Metrics returns request rate, error rate, and p50/p95/p99 latency for one
// deployment over the trailing window (default 1h): a headline snapshot
// (latest point of each series) plus an aligned time series for charting.
func (s *Service) Metrics(ctx context.Context, deploymentID string, window time.Duration) (*DeploymentMetrics, error) {
	if s.prom == nil {
		return nil, ErrMonitoringUnavailable
	}
	if window <= 0 {
		window = defaultWindow
	}
	end := time.Now()
	start := end.Add(-window)
	step := stepFor(window)

	// The rate() lookback must exceed the step so every step has data to
	// average over; shrink it for short windows instead of always using 5m.
	rateWindow := "5m"
	if window < 30*time.Minute {
		rateWindow = "1m"
	}

	requestRateQ := fmt.Sprintf(`sum(rate(prediction_requests_total{deployment_id=%q}[%s]))`,
		deploymentID, rateWindow)
	errorRateQ := fmt.Sprintf(
		`clamp_min(sum(rate(prediction_errors_total{deployment_id=%q}[%s])), 0) / clamp_min(sum(rate(prediction_requests_total{deployment_id=%q}[%s])), 1e-9)`,
		deploymentID, rateWindow, deploymentID, rateWindow)

	requestRate, err := s.prom.QueryRange(ctx, requestRateQ, start, end, step)
	if err != nil {
		return nil, fmt.Errorf("monitoring: query request_rate: %w", err)
	}
	errorRate, err := s.prom.QueryRange(ctx, errorRateQ, start, end, step)
	if err != nil {
		return nil, fmt.Errorf("monitoring: query error_rate: %w", err)
	}
	p50, err := s.prom.QueryRange(ctx, latencyQuantileQuery(deploymentID, rateWindow, 0.50), start, end, step)
	if err != nil {
		return nil, fmt.Errorf("monitoring: query latency p50: %w", err)
	}
	p95, err := s.prom.QueryRange(ctx, latencyQuantileQuery(deploymentID, rateWindow, 0.95), start, end, step)
	if err != nil {
		return nil, fmt.Errorf("monitoring: query latency p95: %w", err)
	}
	p99, err := s.prom.QueryRange(ctx, latencyQuantileQuery(deploymentID, rateWindow, 0.99), start, end, step)
	if err != nil {
		return nil, fmt.Errorf("monitoring: query latency p99: %w", err)
	}

	m := &DeploymentMetrics{
		DeploymentID: deploymentID,
		Window:       window.String(),
		RequestRate:  lastValue(requestRate),
		ErrorRate:    lastValue(errorRate),
		LatencyP50:   lastValue(p50) * 1000, // seconds → ms
		LatencyP95:   lastValue(p95) * 1000,
		LatencyP99:   lastValue(p99) * 1000,
		Series:       mergeSeries(requestRate, errorRate, p95),
	}
	if s.grafanaURL != "" {
		m.GrafanaURL = fmt.Sprintf("%s/d/%s?var-deployment=%s",
			strings.TrimRight(s.grafanaURL, "/"), s.grafanaDashboardUID, deploymentID)
	}
	return m, nil
}

// Alerts returns currently active alerts scoped to one deployment.
func (s *Service) Alerts(ctx context.Context, deploymentID string) ([]Alert, error) {
	if s.am == nil {
		return nil, ErrMonitoringUnavailable
	}
	return s.am.ListAlerts(ctx, deploymentID)
}

// AllAlerts returns every currently active alert across all deployments,
// for the top-level Monitoring page.
func (s *Service) AllAlerts(ctx context.Context) ([]Alert, error) {
	if s.am == nil {
		return nil, ErrMonitoringUnavailable
	}
	return s.am.ListAlerts(ctx, "")
}

func latencyQuantileQuery(deploymentID, rateWindow string, quantile float64) string {
	return fmt.Sprintf(
		`histogram_quantile(%v, sum by (le) (rate(prediction_latency_seconds_bucket{deployment_id=%q}[%s])))`,
		quantile, deploymentID, rateWindow)
}

// stepFor targets roughly 120 points regardless of window length, floored at
// 15s so short windows don't produce a degenerate 1-2 point chart.
func stepFor(window time.Duration) time.Duration {
	step := window / 120
	if step < 15*time.Second {
		step = 15 * time.Second
	}
	return step
}

func lastValue(samples []Sample) float64 {
	if len(samples) == 0 {
		return 0
	}
	return samples[len(samples)-1].Value
}

// mergeSeries zips three range-query results (same start/end/step, so
// timestamps align whenever a series has data) into one array of points. A
// deployment with no traffic yet returns an empty series rather than an
// error.
func mergeSeries(requestRate, errorRate, latencyP95 []Sample) []MetricPoint {
	base := requestRate
	if len(base) == 0 {
		base = errorRate
	}
	if len(base) == 0 {
		base = latencyP95
	}
	if len(base) == 0 {
		return []MetricPoint{}
	}

	reqByTS := indexByTimestamp(requestRate)
	errByTS := indexByTimestamp(errorRate)
	latByTS := indexByTimestamp(latencyP95)

	points := make([]MetricPoint, 0, len(base))
	for _, s := range base {
		key := s.Timestamp.Unix()
		points = append(points, MetricPoint{
			Timestamp:   s.Timestamp,
			RequestRate: reqByTS[key],
			ErrorRate:   errByTS[key],
			LatencyP95:  latByTS[key] * 1000, // seconds → ms
		})
	}
	return points
}

func indexByTimestamp(samples []Sample) map[int64]float64 {
	m := make(map[int64]float64, len(samples))
	for _, s := range samples {
		m[s.Timestamp.Unix()] = s.Value
	}
	return m
}
