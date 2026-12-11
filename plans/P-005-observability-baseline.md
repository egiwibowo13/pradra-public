# P-005 — Observability Baseline

- Milestone: M0
- Status: DONE
- Dependencies: P-001
- Doc Ref: docs/28-technology-stack.md
- Started: 2026-07-07
- Finished: 2026-07-07

## Goal
Logging terstruktur, metrics Prometheus, tracing OpenTelemetry dari commit pertama.

## Scope
In:
- Structured JSON logger (slog) di internal/pkg/logger
- Prometheus metrics middleware (http_request_duration_seconds, http_requests_total with labels)
- Otel tracer exporter (otlp)
- /metrics endpoint
- Compose tambah Tempo + Grafana + Loki (minimal) opsional
Out:
- Dashboards (P-071)
- Alerting (P-072)

## Tasks
- [x] Logger pkg
- [x] Metrics middleware
- [x] Otel setup + exporter
- [x] /metrics
- [x] Compose observability stack
- [x] Make targets

## Acceptance Criteria
- [x] /metrics expose counter+histogram
- [x] Log JSON dengan request_id
- [x] Span tercatat di tracer

## Notes
Observability diaktifkan dari commit pertama agar baseline telemetri selalu hadir, bukan retrofit.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-07 | DOING | Mulai P-005. |
| 2026-07-07 | DONE | internal/pkg/observability: Metrics (private registry, http_requests_total + http_request_duration_seconds + http_inflight_requests middleware, /metrics handler) + SetupTracer (OTLP/HTTP exporter, no-op bila endpoint kosong). server.Options.Metrics → /metrics route + middleware (dipindah ke stack awal agar chi kompilasi benar). cmd/aiforge: SetupTracer + otelhttp.NewHandler wrap + tracerShutdown on graceful shutdown. config: AIFORGE_OTEL_EXPORTER_OTLP_ENDPOINT, AIFORGE_OTEL_SAMPLE_RATIO. Compose obs: docker-compose.observability.yml (Prometheus v2.55, Tempo 2.6, Loki 3.3.2, Grafana 11.4) + configs di observability/. Make: up-obs/down-obs/logs-obs. Deps dipin agar floor go 1.23 (protobuf v1.34.1). Tests: metrics_test (counter+histogram di /metrics), tracer_test (span recorded via tracetest in-memory exporter, noop shutdown). Live: /metrics 200 + counter/histogram ter-ekspos. Catatan WSL2: scrape host app dari container gagal (isolasi Docker Desktop/WSL2) — akan teratasi saat app di-container (P-006). |