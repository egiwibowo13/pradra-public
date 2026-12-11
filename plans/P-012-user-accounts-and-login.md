# P-012 — User Accounts and Login

- Milestone: M1
- Status: DONE
- Dependencies: P-010
- Doc Ref: docs/20-user-management.md, docs/25-security.md
- Started: 2026-07-07
- Finished: 2026-07-07

## Goal
User accounts + password login + JWT/session untuk autentikasi pengguna.

## Scope
In:
- Tabel `users` dengan auth fields (email, password_hash, status, timestamps)
- Password hashing argon2id
- `POST /v1/auth/login` (return access + refresh token)
- `POST /v1/auth/refresh` (rotate refresh token)
- `GET /v1/me` (profil current user)
- JWT issue/verify (access short-lived, refresh longer)
- Auth middleware real (menggantikan placeholder P-001)
- Logout / revoke refresh token
Out:
- API tokens (P-013)
- RBAC (P-014)
- SSO (P-084)
- Password reset (post-MVP)

## Tasks
- [x] Migration users auth fields — users auth fields (password_hash, last_login_at) sudah di 0001; added migration 0002_refresh_tokens untuk rotation/revocation
- [x] Auth service (login, refresh, revoke)
- [x] Login/refresh handlers
- [x] JWT pkg (issue/verify access+refresh) — internal/pkg/auth (HS256, no external dep)
- [x] Auth middleware real — httpserver.Auth menggantikan AuthPlaceholder
- [x] Logout/revoke refresh
- [x] Tests unit + integration

## Acceptance Criteria
- [x] login return access + refresh token
- [x] `/me` dengan token valid sukses
- [x] wrong password → 401
- [x] password di-hash argon2id
- [x] refresh token rotate (lama invalid)

## Notes
Argon2id dipilih sebagai default OWASP-recommended. Refresh rotation diterapkan untuk mitigasi token theft; simpan refresh family/jti jika perlu revocation granular.

Implementasi: internal/pkg/auth (JWT HS256 manual via crypto/hmac + crypto/sha256, argon2id via x/crypto/argon2). Refresh token persisten di tabel `refresh_tokens` (jti, family_id, status, expires_at). Rotation: refresh → revoke old jti, issue new jti in same family; reuse of revoked/unknown jti → revoke whole family (theft detection). Endpoint public: POST /auth/register, /auth/login, /auth/refresh, /auth/logout. Protected: GET /me. Auth middleware skip /api/v1/auth/* dan /api/v1 root, enforce Bearer access token di route lain. Config: AIFORGE_JWT_SECRET, AIFORGE_ACCESS_TOKEN_TTL (15m), AIFORGE_REFRESH_TOKEN_TTL (7d). Register endpoint ditambahkan sebagai bootstrap MVP (invite flow out-of-scope per plan). RBAC di P-014, API tokens di P-013.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-07 | DONE | User accounts + auth: internal/pkg/auth (auth.go JWT HS256 issue/verify access+refresh, password.go argon2id Hash/Compare constant-time), internal/modules/user (model/repository/service/http). Migration 0002_refresh_tokens (jti unique, family_id, status active/revoked, expires_at). Service: Register (validasi email+password≥8, argon2id), Login (verify+no-leak 401, issue tokens, update last_login), Refresh (rotation + theft detection: reuse→revoke family), Logout (revoke jti), Me. HTTP: /auth/register,login,refresh,logout (public), /me (protected). httpserver.Auth middleware real (skip /api/v1/auth/* + root, Bearer access token, set Principal). server.Options.Auth + cmd/aiforge wiring (TokenManager + verifier + userSvc). config JWTSecret/AccessTTL/RefreshTTL. OpenAPI: tag Auth + 5 endpoints + schema (User/TokenPair/Register/Login/Refresh + Unauthorized response + bearerAuth securityScheme). Deps: x/crypto argon2 promoted direct. Tests: auth pkg unit (JWT tamper/expiry/sig + password hash/compare/salt), user service unit (register/login/wrong-pwd/no-leak/refresh-rotation/reuse-revoke/logout), HTTP (register→login→/me 401&200→refresh→logout), repo integration (create/getByEmail/conflict/notFound/refresh rotation+family revoke). go build/vet/test green, openapi-lint + codegen green. M1: 3/6. |