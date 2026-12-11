# P-107 — Deployment Prediction UI

- Milestone: FE
- Status: DONE
- Dependencies: P-060, P-062, P-100
- Doc Ref: docs/27-ui-ux-guidelines.md
- Started: 2026-07-09
- Finished: 2026-07-09

## Goal
Deployment & prediction UI.

## Scope
In:
- deployment list/create/stop
- endpoint display
- try-it playground (test prediction dari UI)
- prediction history viewer
Out:
- canary rollout UI

## Tasks
- [x] deployment pages (list/create/stop)
- [x] endpoint display
- [x] playground (try-it prediction)
- [x] history table
- [x] tests

## Acceptance Criteria
- [x] create/stop deployment
- [x] playground predicts
- [x] history list

## Notes
Playground mengirim payload JSON; tampilkan response + latency.

Implementation:
- Regenerated `web/src/api/schema.d.ts` (`pnpm api:gen`) — the OpenAPI spec already defined the deployment/predict/history paths + schemas, but the committed client types were stale and lacked them. No spec change needed.
- `pages/deployments/DeploymentsPage.tsx`: list (status filter, polls while `starting`), New-deployment dialog (capability_id + production-model picker + environment), inline Start/Stop, row → detail.
- `pages/deployments/DeploymentDetailPage.tsx`: endpoint display, health badge (polled), try-it playground (JSON inputs → `POST /predict/{capability}`, shows shaped outputs + client-measured latency; disabled unless running), prediction-history table (P-063).
- `StatusBadge`: added `starting` (amber); `running`/`failed` already covered.
- Routes `/deployments`, `/deployments/:deploymentId` (replaced placeholder).
- Tests: DeploymentsPage (list + create) and DeploymentDetailPage (endpoint/health/history + playground predict). 56 web tests pass (+4).

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-09 | DONE | Deployment list/create/start/stop + endpoint + try-it playground + history. Regenerated stale API types. Build/lint/tests green. |