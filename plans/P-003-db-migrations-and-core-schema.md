# P-003 — DB Migrations and Core Schema

- Milestone: M0
- Status: DONE
- Dependencies: P-001, P-002
- Doc Ref: docs/23-database-design.md
- Started: 2026-07-07
- Finished: 2026-07-07

## Goal
Migration tooling + tabel inti multi-tenant.

## Scope
In:
- Pilih golang-migrate atau goose
- Folder migrations/
- Migration 0001 init: organizations, workspaces, workspace_members, users, api_tokens, roles, permissions, role_permissions, user_roles, audit_logs
- Konvensi (uuid PK, created_at/updated_at/updated_by, deleted_at soft delete, tenant_id/org_id/workspace_id)
- internal/pkg/db (pgx)
- Seeding minimal
Out:
- Tabel business per module (di plan masing-masing)

## Tasks
- [x] Setup migrate tool
- [x] Migration 0001
- [x] db package pgx + helper transaction
- [x] Test terhadap compose postgres
- [x] make migrate-up/down/create

## Acceptance Criteria
- [x] `make migrate-up` jalan di compose
- [x] `make migrate-down` rollback
- [x] db package connect & query sample sukses

## Notes
Konvensi PK uuid + audit kolom wajib untuk semua tabel core maupun business agar konsisten lintas module.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-07 | DOING | Mulai P-003. |
| 2026-07-07 | DONE | golang-migrate (CLI via Docker migrate/migrate:v4.17.1 di network aiforge). migrations/0001_init.up/down.sql: users, organizations, roles, permissions, role_permissions, workspaces, workspace_members, user_roles, api_tokens, audit_logs (uuid PK, audit cols, soft delete, tenant scoping, updated_at trigger). internal/pkg/db: pgx/v5 v5.6.0 Pool + Health + InTx. Makefile: migrate-up/down/down-all/create/version. `make migrate-up` ok, `migrate-down 1` rollback ok, up ulang ok. Integration test (TestPoolHealthAndQuery, TestCoreTablesPresent, TestInTxCommitAndRollback) green vs compose postgres. |