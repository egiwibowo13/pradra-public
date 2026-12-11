# P-063 — Prediction History

- Milestone: M6
- Status: DONE
- Dependencies: P-062
- Doc Ref: docs/15-prediction-service.md
- Started: 2026-07-08
- Finished: 2026-07-08

## Goal
Record & retain prediction history.

## Scope
In:
- prediction_history (TimescaleDB hypertable atau table partitioned)
- async write (don't block prediction)
- fields (deployment_id, request, response, latency, user/token, timestamp)
- query endpoint GET /v1/deployments/{id}/history
- retention config + cleanup job

Out:
- analytics dashboards (post-MVP)

## Tasks
- [x] schema prediction_history (hypertable/partitioned)
- [x] async logger (non-blocking)
- [x] query handlers GET /v1/deployments/{id}/history
- [x] retention config + cleanup job
- [x] tests

## Acceptance Criteria
- [x] predictions logged async (tidak block prediction)
- [x] queryable by deployment + time range
- [x] retention deletes old records

## Notes
Pilih TimescaleDB hypertable bila tersedia; fallback partitioned table by timestamp. Async write via queue/channel agar latensi prediksi tidak terganggu.

Keputusan implementasi:
- Migration 0020_prediction_history: TimescaleDB tidak di stack MVP → plain table + index (deployment_id, created_at DESC) utk query time-range + index created_at utk retention sweep. Kolom deployment_id/capability_id/user_id TANPA FK (event table high-volume, append-mostly) → history bertahan setelah deployment dihapus, hanya dipangkas retention. Bisa dipromosikan ke hypertable/partisi nanti tanpa ubah kontrak app.
- Async writer `HistoryService` (mirror audit.Service): buffered channel + goroutine drain di background context (request cancel tak batalkan write); buffer penuh → drop + warn (latensi prediksi tak boleh stall). Close() flush saat shutdown (dipanggil sebelum pool.Close di main).
- Hook: prediction.Service.Predict ukur latensi (time.Since seputar predictor call) lalu recordHistory async — success (outputs) atau failed (error). Hanya event yang mencapai inference dicatat (bukan 422/404/503 pra-inference). Route diperkaya DeploymentID; RouteRegistrar.Register(ctx, cap, deploymentID, endpoint, artifactRef). user_id dari principal (parse UUID; nil bila token non-uuid).
- Query GET /v1/deployments/{id}/history: filter from/to (RFC3339), page/page_size, newest first. Mount terpisah `MountHistoryRoutes` (history service di-wire independen dari inference).
- Retention: `StartRetention(interval)` ticker → DeleteOlderThan(now-retention). Config: AIFORGE_PREDICTION_HISTORY_RETENTION (default 30d), _CLEANUP_INTERVAL (1h), _BUFFER (1024). retention/interval 0 → nonaktif.
- Tests: unit (async record→list, retention sweep, predict-records success/failure, list validasi) + http (list, bad time param 400, RFC3339 range — UTC "Z" krn '+' di query decode jadi spasi) + integration DB (insert/list round-trip, time-range filter, DeleteOlderThan). Go `go test ./...` + integration hijau. openapi 1 path + 2 schema + regen + lint.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-08 | DONE | Migration 0020 prediction_history (plain table, no-FK, time+retention index); async HistoryService (channel drain + retention ticker + Close flush) di-hook ke Predict (latensi + success/failed); GET /deployments/{id}/history (time-range+page); config retention/interval/buffer + shutdown flush. Unit+http+integration hijau; openapi + regen + lint. |