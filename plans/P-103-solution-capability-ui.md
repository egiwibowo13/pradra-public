# P-103 — Solution Capability UI

- Milestone: FE
- Status: DONE
- Dependencies: P-020, P-021, P-100
- Doc Ref: docs/27-ui-ux-guidelines.md
- Started: 2026-07-08
- Finished: 2026-07-08

## Goal
AI Solution & Capability UI.

## Scope
In:
- solution list/detail/lifecycle
- capability list/detail
- contract editor (JSON schema)
Out:
- capability versioning graph

## Tasks
- [x] solution pages (list/detail/lifecycle)
- [x] capability pages (list/detail)
- [x] lifecycle controls
- [x] contract editor (JSON schema)
- [x] tests

## Acceptance Criteria
- [x] CRUD solution + capability
- [x] lifecycle buttons berfungsi
- [x] contract validasi tampil

## Notes
Contract editor pakai Monaco/CodeMirror dengan JSON schema validation.

Keputusan implementasi:
- Context switcher (Org + Workspace) di-wire nyata di Topbar (enabler untuk P-103/104/105 karena semua list butuh workspace_id). Zustand store `stores/context.ts` persist ke sessionStorage; ContextSwitcher dropdown list orgs→workspaces; helper `useRequiredWorkspace()` redirect bila belum pilih.
- Contract editor: textarea + JSON.parse validation on blur (bukan Monaco/CodeMirror) untuk hindari dep berat di MVP; tradeoff: no schema-aware autocomplete, tapi validasi syntax tampil. Upgrade ke Monaco post-MVP.
- Acceptance criteria editor: dynamic rule rows (metric/operator/threshold), PATCH /capabilities/{id}.
- Lifecycle: activate/deprecate/archive/revive per status; delete soft via DELETE.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-08 | DOING | Mulai implementasi solutions+capabilities + context switcher. |
| 2026-07-08 | DONE | Build/lint/test green (37 tests). |