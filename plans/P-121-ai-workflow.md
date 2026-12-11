# P-121 — AI Workflow Engine

- Milestone: M9
- Status: DONE (backend)
- Dependencies: P-120, P-062, P-089, P-085, P-015
- Doc Ref: docs/future/02-ai-workflow.md
- Started: 2026-07-11
- Finished: 2026-07-11

## Goal
Komposisi capability jadi DAG workflow: capability step, condition, external action, human approval, transform mapping.

## Scope
In:
- modul `workflow`: definisi versioned (JSON DAG), runs, step runs
- validasi kontrak antar-step saat save (filosofi P-089); definisi `invalid` menolak run baru
- executor via NATS subject `workflow-runs`; snapshot version + deployment saat run start
- trigger: API, schedule (pola P-083), event platform
- approval step: park `awaiting_approval`, TTL → `expired`, re-check saat approve
- idempotency key untuk external action; retry policy per step type
Out:
- transform berupa script/kode (hanya declarative mapping)
- workflow lintas workspace
- editor visual (FE menyusul plan terpisah)

## Tasks
- [x] migrasi: workflows, workflow_versions, workflow_runs, workflow_step_runs (`0027_workflows`)
- [x] validasi DAG + kontrak save-time; deteksi cycle (DFS gray/black); re-validasi saat trigger untuk contract drift
- [x] executor + step handlers (capability/condition/external/approval/transform)
- [x] trigger schedule (pola P-083) & event (`EventOccurred`)
- [x] approval flow (park → approve/reject, TTL → expired, guard re-check saat approve) + audit via middleware
- [x] API `/api/v1/workflows`, `/workflow-runs`, `/workflow-step-runs` (202 pattern)
- [x] tests (unit executor + validate + real-Postgres repo roundtrip)

## Acceptance Criteria
- [x] workflow 2-step (predict → external action) jalan end-to-end (`TestPredictThenExternalEndToEnd`)
- [x] kontrak tidak cocok → gagal saat save, bukan saat run (`TestSaveTimeContractMismatchIsRejected`; live 422)
- [x] approval step park & resume; retry tidak duplikasi side effect (`TestApprovalParkResumeAndIdempotentRetry`)

## Notes
Credentials external action selalu via connector (P-085); tidak pernah di definisi workflow / step record.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-11 | DONE (backend) | Modul `workflow` (`internal/modules/workflow`): definisi versioned (JSON DAG di `workflow_versions`), `workflow_runs` + `workflow_step_runs`, migrasi `0027`. **Save-time validation** (`validate.go`): unik key, cycle detect (DFS), ref hanya ke step upstream (topo order), setiap required input kontrak capability harus dimap + cek kompatibilitas tipe (by-class, permisif saat unknown), connector external harus ada di workspace. Definisi invalid **ditolak 422 saat save** (bukan disimpan invalid) — kecuali **contract drift**: re-validasi saat `Trigger`, kalau kontrak berubah versi ditandai `invalid` + tolak run baru sampai di-save ulang. **Executor** (`executor.go`) resumable walk dari `Start`: capability step lewat jalur prediction ter-validasi (P-061/062), condition (single comparison, no eval), transform (declarative mapping), external_action (via connector, idempotency key stabil `runID:stepKey`), approval (park → `awaiting_approval`, TTL → `expired`, guard di-recheck saat approve — preseden P-083). **Retry policy per step-type**: capability retry saat retryable (MODEL_UNAVAILABLE/timeout), external retry hanya kalau `idempotent`, condition/transform tak pernah. **Snapshot saat start**: versi + deployment aktif tiap capability dibekukan; kalau deployment berubah saat step jalan → run gagal (pelajaran P-081/088). Executor via NATS subject `workflow-runs` (fallback goroutine inline saat tanpa broker), + scheduler (schedule trigger pola P-083 + sweep expiry approval). Wired di `cmd/aiforge` (adapter: predictor→prediction.Service, deployment→route registry, connector→connector.Service; **external action = logging executor placeholder** karena connector P-085 masih inbound-only, outbound connector type = post-MVP). Config `AIFORGE_WORKFLOW_WORKER_ENABLED`, `AIFORGE_WORKFLOW_SWEEP_INTERVAL`. Migrasi up/down/up bersih di Postgres lokal; test unit + repo integration (real PG) hijau; HTTP end-to-end live diverifikasi (invalid save→422, create→201 valid, trigger→202→succeeded, condition branch high/low benar, run via queue worker). **Belum**: FE (plan terpisah), outbound-connector external action nyata, `go test -race` (cgo/gcc tak tersedia di env ini). |
