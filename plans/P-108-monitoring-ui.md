# P-108 — Monitoring UI

- Milestone: FE
- Status: DONE
- Dependencies: P-070, P-100
- Doc Ref: docs/27-ui-ux-guidelines.md, docs/16-monitoring.md
- Started: 2026-07-09
- Finished: 2026-07-09

## Goal
Monitoring UI untuk deployment operasional.

## Scope
In:
- per-deployment operational metrics (rate/error/latency) embedded charts
- link to Grafana
- alert list
Out:
- custom dashboard builder

## Tasks
- [x] metrics charts (Recharts/ECharts)
- [x] link to Grafana
- [x] alert list
- [x] tests

## Acceptance Criteria
- [x] view live metrics per deployment
- [x] alert list menampilkan aktif

## Notes
Metrics via backend proxy ke Prometheus; alert via P-072 endpoint.

Keputusan implementasi:
- Backend baru `internal/modules/monitoring` (sebelumnya skeleton doc.go kosong sejak P-001): read-only proxy — `PrometheusClient.QueryRange` (fixed PromQL, tidak nerima query bebas dari browser, docs/25 least privilege) + `AlertmanagerClient.ListAlerts` (v2 API, filter `deployment_id` label). `Service.Metrics` jalanin 5 range query (request_rate, error_rate, p50/p95/p99 latency — query shape ikut catatan P-070) lalu `mergeSeries` zip jadi satu array `MetricPoint` (request_rate/error_rate/latency_p95 aja yang dpt time-series penuh; p50/p99 cuma headline snapshot biar payload ga bengkak). Endpoint: `GET /deployments/{id}/metrics?range=1h`, `GET /deployments/{id}/alerts`, `GET /monitoring/alerts` (semua deployment, buat halaman landing).
- Config baru `AIFORGE_PROMETHEUS_URL` / `AIFORGE_ALERTMANAGER_URL` / `AIFORGE_GRAFANA_URL` / `AIFORGE_GRAFANA_DASHBOARD_UID` — default kosong (nil-safe, pola sama `TrainingRuntimeURL`), belum dikonfigurasi → 503 `MONITORING_UNAVAILABLE` (bukan crash). `httpserver.CodeMonitoringUnavailable` baru, mirror `CodeModelUnavailable`.
- Path id divalidasi UUID sebelum masuk PromQL/Alertmanager filter string (defense-in-depth, bukan cuma andalin escaping).
- Frontend: `MonitoringSection` (embed di `DeploymentDetailPage`) — stat tiles (request rate/error rate/p50/p95/p99) + dual-axis line chart (request rate kiri, error rate kanan) + chart latency p95 + alert list scoped + link "Open in Grafana" (pakai `grafana_url` dari response, deep link ke dashboard P-071 dengan `var-deployment`). State 503 dirender sebagai notice netral ("isn't configured"), bukan red error box — itu disabled-feature, bukan failure. Halaman baru `/monitoring` (ganti Placeholder P-100): daftar semua alert aktif lintas deployment, klik row → deployment detail.
- Tests: Go (`internal/modules/monitoring`) unit prometheus_client/alertmanager_client (httptest mock, NaN handling, empty result, unconfigured→sentinel) + service (mergeSeries alignment, stepFor, end-to-end Metrics/Alerts via mock server) + http (503/400/200, id validation) — semua green, `go build/vet/test` root hijau. FE: `MonitoringSection.test.tsx` (stat tiles, chart data, alert list, Grafana link, notice 503) + `MonitoringPage.test.tsx` (list, empty state, 503, row-click navigate) + update `DeploymentDetailPage.test.tsx` fixture (503 utk monitoring section biar 2 test lama tetep hijau). `pnpm build/lint/test` hijau (62 test, 21 file).
- Verifikasi live: `make up-obs` (Prometheus/Alertmanager/Grafana beneran) + app lokal dengan env baru diisi → curl `/deployments/{fake-id}/metrics|alerts` dan `/monitoring/alerts` 200 asli (bukan mock) — PromQL tervalidasi jalan di Prometheus asli, filter Alertmanager asli. Browser (Playwright headless, chromium-cli ga tersedia) login → `/monitoring` render bener (screenshot: "No active alerts", sidebar nav ke-highlight), 0 console error dari kode monitoring (403 yang muncul dari `/organizations` di Dashboard, ga terkait — user test baru tanpa org membership). Deployment detail page monitoring section ga sempat divalidasi visual dengan traffic asli (butuh full chain solution→capability→dataset→train→publish→deploy→predict di luar scope verifikasi ini) — tercover unit test dengan data realistis (nilai stat tile exact-match) sebagai gantinya.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-09 | DONE | monitoring module (prometheus_client/alertmanager_client/service/http) + config + wiring cmd/aiforge; openapi 3 endpoint + 6 schema + regen Go/FE; MonitoringSection (DeploymentDetailPage) + MonitoringPage (/monitoring) + route swap dari Placeholder. Go test + FE vitest + build/lint semua hijau. Live verify: real Prometheus/Alertmanager via curl 200, browser screenshot Monitoring page render bener 0 console error. FE: 9/9 — frontend track selesai. |