# P-013 — API Tokens

- Milestone: M1
- Status: DONE
- Dependencies: P-012
- Doc Ref: docs/20-user-management.md, docs/25-security.md
- Started: 2026-07-07
- Finished: 2026-07-07

## Goal
Personal/service API tokens untuk akses programmatic ke API.

## Scope
In:
- Tabel `api_tokens` (id, user_id, name, secret_hash, prefix, scopes, last_used_at, expires_at, timestamps)
- `POST /v1/me/tokens` — issue, return plaintext secret sekali saja
- `GET /v1/me/tokens` — list masked (prefix only)
- `DELETE /v1/me/tokens/{id}` — revoke
- Token auth middleware branch (support JWT & API token)
- Basic scopes: `read`, `write`
- Hashing token secret (SHA-256 / argon2id)
Out:
- Fine-grained scopes (post-MVP)
- Token rotation (post-MVP)

## Tasks
- [x] Migration api_tokens — tabel api_tokens sudah di 0001; migration 0003 menambah kolom `scopes text[]`
- [x] Service issue/list/revoke
- [x] Handlers `/v1/me/tokens` (POST/GET/DELETE)
- [x] Token auth middleware branch (verifier branch JWT vs API token branded `aif_`)
- [x] Hashing token secret (SHA-256)
- [x] Tests unit + integration

## Acceptance Criteria
- [x] create token return plaintext sekali saja
- [x] token usable untuk API call (auth middleware branch mengenali `aif_`)
- [x] revoke works
- [x] list menampilkan masked (prefix only, no plaintext/hash)

## Notes
Token prefix disimpan untuk identifikasi UI tanpa expose secret. Format saran: `aif_<prefix>.<secret>` agar mudah distinguishable dan searchable jika leak.

Implementasi: internal/modules/api_token. Format token `aif_<8hex>.<32hex>`; disimpan `token_hash` = SHA-256(plaintext) (UNIQUE) + `token_prefix` (display). Scopes `read`/`write` disimpan di `scopes text[]`. Service.Issue return plaintext sekali; Authenticate lookup by hash → validasi status/expiry → update last_used_at → return (userID, scopes). Verifier di cmd/aiforge branch: `strings.HasPrefix(token, "aif_")` → apiTokenSvc.Authenticate; else JWT. Principal.Scopes diisi untuk downstream (P-014 RBAC). Endpoint protected /me/tokens (POST/GET/DELETE) butuh principal. httpserver.WithPrincipal helper ditambah untuk test.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-07 | DONE | API tokens: internal/modules/api_token (model/repository/service/http). Migration 0003_api_token_scopes (scopes text[]). Service: Issue (generate aif_<8hex>.<32hex>, SHA-256 hash, persist hash+prefix+scopes, return plaintext sekali), List (masked, per-user isolation), Revoke (status→revoked + revoked_at, scoped ke user), Authenticate (lookup by hash, cek status/expiry, update last_used). HTTP: /me/tokens POST/GET/DELETE (protected, pakai Principal). Verifier branch di cmd/aiforge: aif_ → API token, else JWT; Principal.Scopes diisi. httpserver.Principal +Scopes, +WithPrincipal helper. OpenAPI: /me/tokens endpoints + schema (APIToken/Status/List/Create/IssueResult). Tests: service unit (validation, plaintext-once, authenticate, revoke-blocks, distinct, list isolation), HTTP (create/list-masked/revoke/double-revoke-404, unauth 401), repo integration (issue/authenticate/list/revoke, unknown token, FK user not found). go build/vet/test green, openapi-lint + codegen green. M1: 4/6. |