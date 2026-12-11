# P-043 — Experiment Tracking

- Milestone: M4
- Status: DONE
- Dependencies: P-040
- Doc Ref: docs/11-experiment-tracking.md
- Started: 2026-07-08
- Finished: 2026-07-08

## Goal
Mencatat params, metrics, logs, dan artifacts per training run; mendukung perbandingan dan filter antar run.

## Scope
In:
- Tabel `experiments` (job_id, params, metrics JSON, logs ref, artifacts refs, status, timestamps)
- Handlers `/v1/experiments` + `/v1/experiments/{id}`
- Compare 2+ runs (diff params/metrics)
- List dengan filter (status, algorithm, workspace, time range)
- Artifact link (ref ke S3)
Out:
- Advanced visualization (UI P-105)

## Tasks
- [x] Migration `experiments` (params jsonb, metrics jsonb, refs)
- [x] Service layer (create/get/list/compare)
- [x] HTTP handlers `/v1/experiments` + `/v1/experiments/{id}`
- [x] Artifact link dari training job result
- [x] Comparison endpoint (diff params + metrics)
- [x] List dengan filter
- [x] Tests unit + integration

## Acceptance Criteria
- [x] Run tercatat dengan params + metrics + logs ref + artifacts refs
- [x] Compare runs mengembalikan diff params & metrics
- [x] Filter (status/algorithm/workspace/time) bekerja
- [x] 404 handled untuk experiment tidak ditemukan

## Notes
Experiment tercipta otomatis saat training job selesai; satu job → satu experiment. Logs ref menunjuk ke object storage agar ukuran row tetap kecil.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-08 | Done | Migration, repo/service/handlers, training service recorder hook (OnJobStart/OnJobCompletion), unit + integration + HTTP tests. |