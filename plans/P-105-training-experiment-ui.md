# P-105 — Training Experiment UI

- Milestone: FE
- Status: DONE
- Dependencies: P-040, P-043, P-100
- Doc Ref: docs/27-ui-ux-guidelines.md
- Started: 2026-07-08
- Finished: 2026-07-08

## Goal
Training & experiment UI.

## Scope
In:
- submit training job (pilih algo + params + feature set version)
- job list/status
- experiment detail (params/metrics/logs)
- compare runs
Out:
- hyperparameter tuning UI

## Tasks
- [x] job form (algo + params + feature set version)
- [x] status polling (TanStack Query)
- [x] experiment views (params/metrics/logs)
- [x] compare table
- [x] tests

## Acceptance Criteria
- [x] submit job
- [x] live status
- [x] view experiment
- [x] compare 2 runs

## Notes
Polling via TanStack Query `refetchInterval`; fallback ke SSE/WebSocket bila tersedia.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-08 | DONE | TrainingPage (jobs poll 3s saat queued/running, cancel/retry, submit dialog cascade dataset→feature set→version, algo catalog mirror runtime), ExperimentsSection (filter + pilih 2 run), ExperimentDetailPage (params/metrics/logs_ref), ExperimentComparePage (param/metric diff). Build/lint/test green (47 tests). |