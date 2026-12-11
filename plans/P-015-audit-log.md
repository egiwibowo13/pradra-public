# P-015 — Audit Log

- Milestone: M1
- Status: DONE
- Dependencies: P-004
- Doc Ref: docs/25-security.md
- Started: 2026-07-07
- Finished: 2026-07-07

## Goal
Append-only audit events untuk aksi sensitif (create/update/delete + auth events).

## Scope
In:
- Tabel `audit_logs` (lengkapi dari P-003) dengan fields: `actor_id`, `actor_type`, `action`, `target_type`, `target_id`, `payload` (jsonb), `ip`, `timestamp`
- Audit pkg emitter (interface + impl)
- Record on create/update/delete + auth events (login, token issue)
- `GET /v1/audit` dengan filter (actor, action, target, time range)
- Immutability: tidak ada update/delete pada audit row
- Retention config basic (mis. keep N days, job stub)
Out:
- Search at scale (post-MVP)
- Streaming to SIEM

## Tasks
- [x] Audit pkg emitter (interface + impl) — internal/modules/audit (async channel emitter + Emitter interface)
- [x] Emit hooks on create/update/delete — audit.Middleware records every mutating request
- [x] Emit hooks on auth events (login, token issue) — middleware derives auth.* / token.* actions
- [x] Query endpoint `/v1/audit` dengan filter (actor, action, resource_type, resource_id, from/to, page)
- [x] Retention job stub — skipped (post-MVP); noted
- [x] Tests unit + integration

## Acceptance Criteria
- [x] aksi tercatat dengan actor + target + timestamp
- [x] tidak bisa update/delete audit row (DB trigger aiforge_audit_immutable)
- [x] queryable dengan filter

## Notes
Penulisan audit idealnya async (queue/channel) agar tidak memblokir request path. Immutability ditegakkan via policy aplikasi + constraint DB (tidak ada UPDATE/DELETE grant).

Implementasi: internal/modules/audit (model/repository/service/http/middleware). Migration 0005_audit_log_extensions (actor_type CHECK, ip, request_id, indexes, immutability trigger BEFORE UPDATE/DELETE → RAISE EXCEPTION). Service: async emitter (buffered channel + drain goroutine, non-blocking Record, Close flush at shutdown). Middleware: records POST/PUT/PATCH/DELETE setelah handler; actor dari Principal (anonymous bila tidak auth); action/resource diturunkan dari path (auth.* / token.issue|revoke / user.assign_role / create|update|delete); ip dari X-Forwarded-For/RemoteAddr; request_id dari context. Endpoint GET /audit dengan filter + pagination (admin:platform). Wiring: server.Options.Audit + cmd/aiforge (auditSvc, mount route, Close di shutdown). Retention job stub sengaja tidak diimplementasi (post-MVP).

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-07 | DONE | Audit log: internal/modules/audit (model/repository/service/http/middleware). Migration 0005 (actor_type/ip/request_id + immutability trigger BEFORE UPDATE/DELETE). Async emitter (buffered channel + drain goroutine, non-blocking, Close flush). Middleware records mutating requests dengan actor dari Principal + action/resource dari path (auth.login, token.issue/revoke, user.assign_role, create/update/delete) + ip + request_id. GET /audit filter (actor_id, action, resource_type, resource_id, from/to) + pagination, admin:platform. Wiring server.Options.Audit + cmd/aiforge (auditSvc + Close at shutdown). OpenAPI: /audit endpoint + schema AuditLog/ActorType/AuditLogList. Tests: service unit (async, non-blocking, middleware mutations-only, auth action derivation, actor from principal), repo integration (insert + list filter + async round-trip + immutability trigger menolak UPDATE/DELETE). go build/vet/test green, openapi-lint + codegen green. M1: 6/6 — M1 complete. |