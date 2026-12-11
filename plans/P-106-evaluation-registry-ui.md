# P-106 — Evaluation Registry UI

- Milestone: FE
- Status: DONE
- Dependencies: P-050, P-052, P-100
- Doc Ref: docs/27-ui-ux-guidelines.md
- Started: 2026-07-09
- Finished: 2026-07-09

## Goal
Evaluation & registry UI.

## Scope
In:
- run evaluation
- report view (metrics + confusion matrix)
- acceptance criteria editor
- registry (stages, publish, activate, rollback)
Out:
- A/B deployment UI

## Tasks
- [x] eval form
- [x] report charts (metrics + confusion matrix)
- [x] criteria editor
- [x] registry table + actions (publish/activate/rollback)
- [x] tests

## Acceptance Criteria
- [x] run eval
- [x] view report
- [x] publish/activate/rollback via UI

## Notes
Confusion matrix via Recharts heatmap; metrics line/bar chart.

Implementation:
- `pages/models/ModelsPage.tsx` — registry table (filters name/stage) + register-candidate dialog.
- `pages/models/ModelDetailPage.tsx` — meta, evaluations (run + poll), report, promotion history, publish/activate/rollback dialogs + acceptance-gate preview.
- `pages/models/EvaluationReport.tsx` — metric tiles, Recharts metrics bar, CSS-grid confusion-matrix heatmap.
- Criteria editor already existed on `pages/solutions/CapabilityDetailPage.tsx` (PATCH capability acceptance_criteria); reused, not duplicated.
- Confusion matrix rendered as a CSS-grid heatmap (blue-intensity cells) rather than Recharts — cleaner + testable; metrics use a Recharts bar chart.
- Capability binding for activate/rollback/publish-gate uses a capability_id text field (UUID) — no cascading solution→capability picker in this MVP.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-09 | DONE | Models registry + eval report UI. New routes /models, /models/:modelId. 52 web tests pass (+5). Build+lint green. |