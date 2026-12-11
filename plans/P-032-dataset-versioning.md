# P-032 — Dataset Versioning

- Milestone: M3
- Status: DONE
- Dependencies: P-030
- Doc Ref: docs/08-dataset-management.md
- Started: 2026-07-07
- Finished: 2026-07-07

## Goal
Immutable dataset versions.

## Scope
In:
- `dataset_versions` table (dataset_id, version_number, storage_key, schema snapshot, row_count, created_at).
- Freeze on version create (copy/bump storage object).
- List/get versions.
- Cannot mutate.

Out:
- Diff between versions (post-MVP).

## Tasks
- [x] Migration: create `dataset_versions` table.
- [x] Service layer.
- [x] Handlers `/v1/datasets/{id}/versions`.
- [x] Immutability enforcement.
- [x] Tests.

## Acceptance Criteria
- [x] Create version.
- [x] Cannot update/delete.
- [x] List/get version.
- [x] Lineage to source.

## Notes

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |