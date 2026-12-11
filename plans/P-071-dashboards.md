# P-071 — Dashboards

- Milestone: M7
- Status: DONE
- Dependencies: P-070
- Doc Ref: docs/16-monitoring.md, docs/27
- Started: 2026-07-09
- Finished: 2026-07-09

## Goal
Grafana dashboard per deployment.

## Scope
In:
- Grafana in compose
- dashboard provisioning
- panels (request rate, error rate, latency p50/p95/p99)
- template variable by deployment
- default dashboard

Out:
- custom dashboards (post-MVP)
- UI embedded (P-108)

## Tasks
- [x] grafana config (compose)
- [x] dashboard JSON (panels request rate, error rate, latency p50/p95/p99)
- [x] provisioning config
- [x] test visual

## Acceptance Criteria
- [x] dashboard shows metrics for a deployment
- [x] template variable switches deployment

## Notes
Dashboard default berisi panel inti operasional. Template variable `$deployment` filter semua panel.

Implementation:
- Grafana already in `docker-compose.observability.yml` (P-005). Added dashboard provisioning: mounted `grafana-dashboards.yaml` (provider) + `observability/dashboards/` (JSON) into the container.
- `observability/grafana-datasources.yaml`: pinned Prometheus `uid: prometheus` so provisioned panels reference a stable datasource.
- `observability/dashboards/prediction-operational.json` (uid `aiforge-prediction-ops`): panels — request rate, error rate (percentunit, 1% threshold), latency p50/p95/p99, request rate by status. Template var `$deployment` = `label_values(prediction_requests_total, deployment_id)`, multi + All (`.*`), filters every panel via `deployment_id=~"$deployment"`.
- Verified: ran Grafana 11.4.0 standalone with the mounts → "finished to provision dashboards" (no errors); `/api/dashboards/uid/aiforge-prediction-ops` returns the dashboard with all 4 panels + the deployment template var.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-09 | DONE | Grafana dashboard provisioning + prediction operational dashboard ($deployment var). Verified provisions cleanly in Grafana 11.4.0. |