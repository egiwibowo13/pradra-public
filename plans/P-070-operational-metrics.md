# P-070 — Operational Metrics

- Milestone: M7
- Status: DONE
- Dependencies: P-062
- Doc Ref: docs/16-monitoring.md
- Started: 2026-07-09
- Finished: 2026-07-09

## Goal
Request rate, error rate, latency per deployment.

## Scope
In:
- instrument prediction service → Prometheus metrics (prediction_requests_total, prediction_errors_total, prediction_latency_seconds) with labels (deployment_id, capability_id, status)
- /metrics scrape
- per-deployment aggregation

Out:
- dashboards (P-071)
- alerts (P-072)
- accuracy/drift (P-082)

## Tasks
- [x] instrument prediction service (counter/histogram)
- [x] labels (deployment_id, capability_id, status)
- [x] /metrics endpoint
- [x] scrape config Prometheus
- [x] tests

## Acceptance Criteria
- [x] metrics exposed with deployment label
- [x] scrape works
- [x] query shows rate/error/latency

## Notes
Histogram buckets disesuaikan dengan latency budget P-062. Aggregasi per-deployment via label query.

Implementation:
- `observability.PredictionMetrics` (in `internal/pkg/observability/metrics.go`): `prediction_requests_total`, `prediction_errors_total`, `prediction_latency_seconds`, labels `deployment_id`/`capability_id`/`status`. Registered on the same private registry as HTTP metrics → exposed at the existing `/metrics`.
- Buckets tuned to the P-062 budget (p95<300ms, 10s timeout): `0.005…0.3…10`.
- `prediction.Service.Predict` instrumented via a `MetricsRecorder` interface (nil = off) at each outcome once a route resolves: status ∈ {success, invalid, unavailable, error}. Non-success also increments the error counter so error rate is a direct query. Unknown-capability (no route → no deployment) is intentionally not counted.
- Wired in `cmd/aiforge/main.go` (`predictionSvc.SetMetrics(metrics.Prediction())`); metrics constructed before the module block.
- Scrape: existing `aiforge` job in `observability/prometheus.yml` already scrapes `/metrics`; comment added documenting the prediction series.
- Queries: `rate(prediction_requests_total[5m])` by `deployment_id`; error rate `rate(prediction_errors_total[5m]) / rate(prediction_requests_total[5m])`; latency `histogram_quantile(0.95, sum by (le, deployment_id) (rate(prediction_latency_seconds_bucket[5m])))`.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-09 | DONE | Prediction service instrumented (requests/errors/latency per deployment). Metrics on /metrics, scrape covered. Go tests + vet green. |