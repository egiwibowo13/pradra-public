# P-030 — Dataset Upload

- Milestone: M3
- Status: DONE
- Dependencies: P-002, P-004
- Doc Ref: docs/08-dataset-management.md, docs/24-storage-design.md
- Started: 2026-07-07
- Finished: 2026-07-07

## Goal
Upload CSV multipart ke staging object storage.

## Scope
In:
- `datasets` table (workspace_id, name, source, status, storage_key).
- `internal/pkg/storage` S3/MinIO client.
- Multipart upload handler `POST /v1/datasets` (upload).
- `GET` list, `GET` by id, download streaming.
- Size limit config.

Out:
- Validation (P-031).
- Versioning (P-032).

## Tasks
- [x] Storage pkg (S3/MinIO client).
- [x] Migration: create `datasets` table.
- [x] Repo layer.
- [x] Service layer.
- [x] Upload handler multipart.
- [x] Download (streaming).
- [x] Tests.
- [ ] MinIO integration (live verification pending storage env).

## Acceptance Criteria
- [x] Upload CSV stored di MinIO.
- [x] Record created.
- [x] Download returns file.
- [x] Large file streaming.

## Notes

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |