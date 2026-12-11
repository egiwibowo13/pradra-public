# P-031 — Dataset Validation & Statistics

- Milestone: M3
- Status: DONE
- Dependencies: P-030
- Doc Ref: docs/08-dataset-management.md
- Started: 2026-07-07
- Finished: 2026-07-07

## Goal
Schema detection, quality checks, profiling statistics.

## Scope
In:
- Validation job (parse CSV, infer column types, detect nulls/duplicates/missing).
- Statistics (row count, type, min/max/mean/std for numeric, cardinality for categorical).
- Results stored.
- `GET /v1/datasets/{id}/stats`.
- `GET /v1/datasets/{id}/validation`.

Out:
- Advanced profiling/correlation (post-MVP).

## Tasks
- [x] Validation service (Go or Python).
- [x] Stats computation.
- [x] Handlers.
- [x] Tests.
- [ ] Sample dataset.

## Acceptance Criteria
- [x] Upload triggers validation.
- [x] Stats available.
- [x] Quality errors reported with row refs.

## Notes

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |