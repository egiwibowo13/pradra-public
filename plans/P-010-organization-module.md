# P-010 — Organization Module

- Milestone: M1
- Status: DONE
- Dependencies: P-004
- Doc Ref: docs/18-organization.md
- Started: 2026-07-07
- Finished: 2026-07-07

## Goal
CRUD organization lengkap dengan lifecycle (active/suspended) dan konfigurasi (name, settings JSON).

## Scope
In:
- Model `Organization` (id, name, slug, status, settings JSON, timestamps)
- Repository pgx untuk organizations
- Service layer dengan validasi bisnis
- HTTP handlers `/v1/organizations` (create/list/get/update/delete)
- Lifecycle transition: active ↔ suspended dengan validasi state
- Config: name + settings JSON (free-form key/value)
- Migration tambahan untuk organizations jika perlu (detail kolom dari P-003)
- OpenAPI endpoints didokumentasikan
- Tests unit + integration
Out:
- Workspace (P-011)
- User (P-012)
- Billing

## Tasks
- [x] Migration organizations detail (slug unique, status enum, settings jsonb) — already covered by 0001_init.up.sql (no new migration needed)
- [x] Repository pgx (CRUD + lifecycle)
- [x] Service layer + validasi bisnis
- [x] HTTP handlers `/v1/organizations`
- [x] Lifecycle transition validation (provisioned→active→suspended→active→deleted)
- [x] OpenAPI endpoints
- [x] Tests unit + integration

## Acceptance Criteria
- [x] create/list/get/update/delete via API sukses
- [x] lifecycle transition valid ditolak jika ilegal
- [x] 404 handled untuk org tidak ditemukan

## Notes
Slug unique untuk identifikasi org yang human-readable. Settings JSON disimpan sebagai jsonb agar fleksibel tanpa schema migration per field.

Lifecycle endpoints: `POST /{id}/activate` (provisioned→active), `POST /{id}/suspend` (active→suspended), `POST /{id}/reactivate` (suspended→active), `DELETE /{id}` (→deleted, soft delete). Setiap endpoint menolak transisi ilegal dengan 422.

Organisasi dibuat dalam status `provisioned` (sesuai docs/18 lifecycle). `owner_id` nullable — diisi oleh P-012 (user accounts) saat auth tersedia.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-07 | DONE | Module organization lengkap: model.go (Organization, Status, state machine, slug/config validation), repository.go (pgx CRUD + lifecycle, unique-violation→conflict, no-rows→not-found), service.go (validasi bisnis + transisi state), http.go (chi routes /api/v1/organizations + lifecycle endpoints, envelope {data}/{data,page} per docs/22), OpenAPI endpoints + schema (OrganizationStatus/Organization/Page/List/Create/Update + Conflict/ValidationError responses). Wiring: server.Options.MountV1 + cmd/aiforge mount org service saat DB pool aktif. Tests: unit (service+HTTP via real chi router) + integration (repo vs compose postgres). go build/vet/test green, openapi-lint + codegen green, server startup db pool ready terverifikasi. |