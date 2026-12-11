# P-044 — Candidate Model Registration

- Milestone: M4
- Status: DONE
- Dependencies: P-043
- Doc Ref: docs/07-ai-model.md, docs/13-model-registry.md
- Started: 2026-07-08
- Finished: 2026-07-08

## Goal
Mendaftar candidate model dari experiment lengkap dengan version auto-increment dan lineage ke experiment + feature set.

## Scope
In:
- Tabel `models` (candidate stage, workspace_id, name, version, experiment_id, feature_set_version_id, algorithm, artifact ref, timestamps)
- Register candidate dari experiment
- Auto-increment version per (workspace_id, name)
- Lineage query (model → experiment → feature set version)
- Handlers `/v1/models` (list/get/register candidate)
Out:
- Registry stages (P-052)

## Tasks
- [x] Migration `models` (version auto-increment, lineage FK)
- [x] Service layer (register candidate, get, list)
- [x] Auto-increment version per (workspace_id, name)
- [x] Lineage query (model → experiment → feature set)
- [x] HTTP handlers `/v1/models` + `/v1/models/{id}`
- [x] Tests unit + integration

## Acceptance Criteria
- [x] Register candidate dari experiment via API sukses
- [x] Version auto-increment per (workspace_id, name)
- [x] Lineage ke experiment + feature set version dapat di-query
- [x] 404 handled untuk model tidak ditemukan

## Notes
Stage awal selalu `candidate`; transisi ke staging/prod diatur P-052. Versioning dibuat per (workspace_id, name) agar model berbeda namespace tidak tabrakan.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-08 | Done | Migration, repo (atomic version auto-increment + retry on race), service (RegisterCandidate pulls algorithm/fsv/artifact from succeeded experiment), lineage endpoint, handlers, unit + integration + HTTP tests. Verified against real Postgres. |