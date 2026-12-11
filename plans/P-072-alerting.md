# P-072 — Alerting

- Milestone: M7
- Status: DONE
- Dependencies: P-070
- Doc Ref: docs/16-monitoring.md
- Started: 2026-07-09
- Finished: 2026-07-09

## Goal
Alert on latency & error rate.

## Scope
In:
- Prometheus alerting rules (high error rate, high latency p95)
- AlertManager config
- routes to chat/email/pager (stub webhook for MVP)
- silence/ack

Out:
- ML drift alerts (P-082)
- anomaly (post-MVP)

## Tasks
- [x] alerting rules YAML (high error rate, high latency p95)
- [x] alertmanager config
- [x] notification webhook stub
- [x] tests

## Acceptance Criteria
- [x] trigger condition → alert fired → webhook hit
- [x] alert resolves when condition clears

## Notes
MVP route ke stub webhook; integrasi chat/email/pager nyata post-MVP. Silence/ack via AlertManager API.

Implementation:
- `observability/alert-rules.yml`: `PredictionHighErrorRate` (error/req > 5% for 5m, severity critical) and `PredictionHighLatencyP95` (p95 latency > 300ms for 10m, severity warning), grouped by `deployment_id`. Built on P-070 metrics. `clamp_min` guards divide-by-zero on idle deployments.
- Wired into `prometheus.yml` via `rule_files` + `alerting.alertmanagers` → alertmanager:9093.
- `observability/alertmanager.yml`: single route → `webhook` receiver, `send_resolved: true`, group by alertname+deployment_id.
- Stub receiver: `mendhak/http-https-echo` service `webhook` in the observability compose (logs payload, 200). Alertmanager service added too.
- Silence/ack: via the Alertmanager UI/API (port 9093).
- Tests: `observability/alert-rules.test.yml` promtool unit tests — error-rate alert fires at eval 10m and resolves (empty) at 18m; latency alert fires at 15m. `make test-alerts` runs `promtool check rules` + `test rules`.
- Verified end-to-end: posted a firing alert to a live Alertmanager (0.27.0) → the webhook stub received the `status:"firing"` payload with the `deployment_id` label. Rule fire/resolve covered by promtool.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-09 | DONE | Error-rate + p95 latency alerts, Alertmanager → webhook stub. promtool rule tests (fire + resolve) + live AM→webhook delivery verified. |