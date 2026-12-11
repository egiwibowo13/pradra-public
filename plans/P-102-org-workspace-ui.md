# P-102 — Org Workspace UI

- Milestone: FE
- Status: DONE
- Dependencies: P-010, P-011, P-100
- Doc Ref: docs/27-ui-ux-guidelines.md
- Started: 2026-07-08
- Finished: 2026-07-08

## Goal
Org & workspace management UI.

## Scope
In:
- org list/detail/settings
- workspace list/detail
- members management
- role assignment
Out:
- SSO config UI

## Tasks
- [x] org pages (list/detail/settings)
- [x] workspace pages (list/detail)
- [x] members management
- [x] role assignment form
- [x] tests

## Acceptance Criteria
- [x] CRUD org & workspace
- [x] manage members
- [x] role select berfungsi

## Notes
Gunakan komponen table reusable; pagination via TanStack Query.

Keputusan implementasi:
- Routing di bawah `/administration`: list org (`/administration`), detail org (`/administration/organizations/:orgId`), detail workspace (`/administration/workspaces/:wsId`); breadcrumb per docs/27.
- Komponen reusable baru: `DataTable` (generic columns + loading/error/empty state + row click), `PaginationBar` (Page meta prev/next), `StatusBadge` (mapping status→warna per docs/27), `ConfirmDialog` (Radix, destructive actions).
- Org list: tabel + create dialog (RHF+Zod, validasi slug regex API); detail: settings form (PATCH name, slug read-only), lifecycle actions per status (provisioned→Activate, active→Suspend, suspended→Reactivate), Delete dengan confirm, daftar workspace org + create workspace dialog.
- Workspace detail: header + Archive/Restore/Delete (semua confirm), tabel members (role di-resolve ke nama via GET /roles), Add member dialog (user_id UUID + optional workspace-scope role utk membership role_id), Remove dengan confirm.
- Role assignment: dialog per member → pilih role dari GET /roles; scope otomatis (platform tanpa scope_id, organization→org id workspace, workspace→ws id) → POST /users/{userID}/roles.
- Tests 8 baru (list org, create org + validasi slug, detail org + workspaces + suspend, workspace members render + resolve role name, add member body, remove confirm DELETE, assign role body scope workspace).

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-08 | DOING | Mulai admin UI. |
| 2026-07-08 | DONE | 24 tests green (8 baru); lint + build pass. |