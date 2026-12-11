# P-033 — Feature Set Definition

- Milestone: M3
- Status: DONE
- Dependencies: P-032
- Doc Ref: docs/09-feature-engineering.md
- Started: 2026-07-07
- Finished: 2026-07-07

## Goal
Define features, target, encoding, scaling.

## Scope
In:
- `feature_sets` table (dataset_version_id, name, features JSON array [{column, type, encoding, scaling}], target_column, problem_type).
- Handlers `/v1/datasets/{id}/feature-sets`.
- Preview transform on sample rows.

Out:
- Feature validation output (P-034).

## Tasks
- [x] Migration: create `feature_sets` table.
- [x] Service layer.
- [x] Handlers `/v1/datasets/{id}/feature-sets`.
- [x] Preview endpoint.
- [x] Tests.

## Acceptance Criteria
- [x] Define feature set.
- [x] Preview transform returns sample rows.
- [x] Config persisted & valid.

## Notes

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |