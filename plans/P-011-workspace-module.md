# P-011 — Workspace Module

- Milestone: M1
- Status: DONE
- Dependencies: P-010
- Doc Ref: docs/19-workspace.md
- Started: 2026-07-07
- Finished: 2026-07-07

## Goal
CRUD workspace di bawah organization beserta membership (add/remove/list members).

## Scope
In:
- Tabel `workspaces` + `workspace_members`
- Handlers `/v1/workspaces` (create/list/get/update/delete)
- Handlers `/v1/workspaces/{id}/members` (add/remove/list)
- Role assignment stub (menyimpan role label, enforcement di P-014)
- Isolation by workspace pada level query (workspace_id wajib)
Out:
- RBAC enforcement (P-014)
- Invite email flow

## Tasks
- [x] Migration workspaces + workspace_members — already covered by 0001_init.up.sql (no new migration needed)
- [x] Repository pgx
- [x] Service layer
- [x] Handlers `/v1/workspaces`
- [x] Membership ops (add/remove/list)
- [x] Tests unit + integration

## Acceptance Criteria
- [x] workspace dibuat di bawah org
- [x] members add/remove/list sukses
- [x] cross-workspace isolation enforced di query level

## Notes
Workspace selalu scoped ke org_id. Workspace_members menyimpan user_id + role label; constraint & foreign key wajib untuk integritas.

Workspace slug unique per-organization (UNIQUE(organization_id, slug)), bukan global. Lifecycle: active → archived → active (restore) → deleted (soft delete). Endpoint: `/api/v1/workspaces` (POST body berisi `organization_id`; GET filter `?organization_id=…`), `/api/v1/workspaces/{id}` (get/patch/delete), `/{id}/archive`, `/{id}/restore`, `/{id}/members` (POST/GET), `/{id}/members/{userID}` (DELETE).

`role_id` pada membership optional (stub) — enforcement RBAC di P-014. Validasi org & user existence mengandalkan FK database (23503 → not-found).

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-07 | DONE | Module workspace lengkap: model.go (Workspace, Member, Status lifecycle active/archived/deleted, MemberStatus, slug + config validation), repository.go (pgx CRUD workspace + membership; mapDBError generic untuk 23505→conflict, 23503→not-found, ErrNoRows→not-found), service.go (validasi, List wajib organization_id untuk isolation, transisi state strict, membership ops), http.go (chi routes /api/v1/workspaces + members, envelope {data}/{data,page} per docs/22). OpenAPI: tag Workspaces + 10 endpoints + schema (WorkspaceStatus/Workspace/Page/List/Create/Update/WorkspaceMember/MemberEnvelope/MemberList/MemberCreate). Schema workspaces + workspace_members sudah ada di 0001 → tanpa migration baru. Wiring: cmd/aiforge mount workspace service saat DB pool aktif. Tests: unit (service+HTTP via real chi router) + integration (repo vs compose postgres, seed org & user, cleanup idempotent). go build/vet/test green, openapi-lint + codegen green. |