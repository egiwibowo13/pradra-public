# P-020 — AI Solution CRUD

- Milestone: M2
- Status: DONE
- Dependencies: P-011
- Doc Ref: docs/05-ai-solution.md
- Started: 2026-07-07
- Finished: 2026-07-07

## Goal
Model business problem sebagai AI Solution dengan lifecycle.

## Scope
In:
- `ai_solutions` table (workspace_id, name, description, domain, status, metadata JSON).
- Lifecycle: draft/active/archived.
- Handlers `/v1/solutions` (CRUD + lifecycle transitions).
- Scoped to workspace.

Out:
- Capability (P-021).
- UI (P-103).

## Tasks
- [x] Migration: create `ai_solutions` table — migration 0006 (workspace_id FK, status enum draft/active/deprecated/archived, metadata jsonb, owner_id FK, version, audit cols, soft delete, UNIQUE(workspace_id,name))
- [x] Repo layer
- [x] Service layer
- [x] Handlers `/api/v1/ai-solutions` (CRUD + lifecycle transitions activate/deprecate/archive/revive)
- [x] Lifecycle validation (draft→active→deprecated→archived→draft)
- [x] OpenAPI spec (tag Solutions + 9 endpoints + schema)
- [x] Tests (unit service+HTTP, integration repo vs DB)

## Acceptance Criteria
- [x] CRUD + lifecycle via API
- [x] Scoped to workspace (List wajib workspace_id; per-workspace name unique)
- [x] 404/409 handled (workspace not found → 404, name conflict → 409)

## Notes

Endpoint: POST/GET `/api/v1/ai-solutions` (workspace_id di body/query), GET/PATCH/DELETE `/api/v1/ai-solutions/{id}`, POST `/{id}/activate|deprecate|archive|revive`. Authenticated via auth middleware; audited via audit middleware. RBAC per-permission enforcement tidak diminta plan P-020 — endpoint authenticated-only (catatan: enforcement solution/capability bisa ditambah nanti dengan extend rbac seed).

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-07 | DONE | AI Solution module: internal/modules/ai_solution (model/repository/service/http). Migration 0006_ai_solutions. Lifecycle draft→active→deprecated→archived→draft (activate/deprecate/archive/revive, strict per-state). Workspace-scoped (List wajib workspace_id, UNIQUE(workspace_id,name) → conflict 409, FK workspace → not-found 404). Soft delete (status=archived + deleted_at). OpenAPI tag Solutions + 9 endpoints + schema (SolutionStatus/Solution/Envelope/List/Create/Update). Wiring cmd/aiforge (solSvc, MountRoutes). Tests: unit (validation, lifecycle, illegal transitions, per-workspace name conflict, list requires workspace) + HTTP (create/get/update, list by workspace + pagination, lifecycle + illegal 422, 404) + integration (create/get, workspace not found, name conflict, list isolation by workspace, lifecycle+delete). go build/vet/test green, openapi-lint + codegen green. M2: 1/3. |