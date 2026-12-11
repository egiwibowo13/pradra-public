# P-004 — API Gateway Scaffolding

- Milestone: M0
- Status: DONE
- Dependencies: P-001, P-003
- Doc Ref: docs/22-api-design.md, docs/25-security.md
- Started: 2026-07-07
- Finished: 2026-07-07

## Goal
HTTP server dengan middleware lengkap + OpenAPI base.

## Scope
In:
- Router (chi/echo)
- Middleware: request-id, recover, structured log, CORS, tenant resolution (placeholder), auth placeholder, rate limit basic
- /healthz /readyz
- Error envelope sesuai docs/22
- OpenAPI 3.1 base spec + codegen setup
- Request validation middleware
Out:
- Auth nyata (P-012)
- Tenant logic penuh (P-010)

## Tasks
- [x] Server bootstrap internal/pkg/httpserver
- [x] Middleware stack
- [x] Error envelope
- [x] openapi/aiforge.yaml base
- [x] Codegen config (oapi-codegen)
- [x] Integration test health & error format

## Acceptance Criteria
- [x] GET /healthz 200
- [x] request-id header ada
- [x] Error JSON sesuai spec
- [x] `make openapi-lint` pass

## Notes
Tenant resolution & auth sengaja placeholder agar P-010/P-012 bisa berjalan paralel tanpa block M0.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-07 | DOING | Mulai P-004. |
| 2026-07-07 | DONE | Router chi v5 + middleware (request-id, recover, structured log, CORS, rate limit per-IP, tenant placeholder, auth placeholder, JSON body limit). /healthz + /readyz (readyz ping DB pool via readyChecker) + /api/v1 root. Error envelope sesuai docs/22 (WriteError/WriteDomainError, NotFound/MethodNotAllowed handlers, ErrorCode constants). internal/pkg/httpserver/http_error.go + middleware.go. cmd/aiforge: optional db.Pool wired, /readyz pings DB, pool.Close() on shutdown. openapi/aiforge.yaml (3.1) + redocly.yaml (rules relaxed untuk scaffolding) + openapi/codegen.yaml (oapi-codegen models → internal/api/gen). Makefile: openapi-lint (redocly/cli:1.27.0), openapi-codegen. Tests: server_test (healthz/readyz/readyz-fail/request-id/404 envelope/CORS). `make openapi-lint` pass, `make openapi-codegen` pass, go build/vet/test green, live smoke test /healthz /readyz /api/v1 404 verified. |