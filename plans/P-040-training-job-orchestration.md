# P-040 — Training Job Orchestration

- Milestone: M4
- Status: DONE
- Dependencies: P-034, P-002
- Doc Ref: docs/10-training-engine.md
- Started: 2026-07-08
- Finished: 2026-07-08

## Goal
Queue, worker dispatch, dan status management untuk training jobs dari submit hingga selesai.

## Scope
In:
- Tabel `training_jobs` (workspace_id, feature_set_version_id, algorithm, hyperparams JSON, status [queued/running/succeeded/failed], result, timestamps)
- Job dispatch ke queue (NATS)
- Go worker consumer dispatch ke Python runtime
- Status updates (queued → running → succeeded/failed)
- Handlers `/v1/jobs` + `/v1/jobs/{id}`
- Retry basic untuk transient failure
- Cancellation job
Out:
- Algorithm implementation (P-042)
- Python training runtime (P-041)

## Tasks
- [x] Migration `training_jobs` (status enum, hyperparams jsonb, result jsonb)
- [x] Queue pkg (NATS publish/consume wrapper)
- [x] Worker dispatcher Go → Python runtime
- [x] Status update service (state transition + audit)
- [x] HTTP handlers `/v1/jobs` (submit/list/get) + `/v1/jobs/{id}` (cancel)
- [x] Retry basic pada transient failure
- [x] Cancellation flow (mark cancelled, signal worker)
- [x] Tests unit + integration

## Acceptance Criteria
- [x] Submit job → status queued → worker runs → status updated ke succeeded/failed
- [x] Cancel job berfungsi (status cancelled, worker berhenti jika running)
- [x] Retry pada transient failure mengembalikan job ke queued
- [x] 404 handled untuk job tidak ditemukan

## Notes
Status transition dibuat eksplisit untuk mencegah illegal move (e.g. succeeded → running). Dispatch ke Python runtime via queue agar decoupled; kontrak detail ditetapkan di P-041.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |