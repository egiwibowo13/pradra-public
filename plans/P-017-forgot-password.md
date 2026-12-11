# P-017 — Forgot Password / Password Reset

- Milestone: M1
- Status: DONE
- Dependencies: P-012
- Doc Ref: docs/20-user-management.md, docs/25-security.md
- Started: 2026-07-15
- Finished: 2026-07-15

## Goal
User lupa password bisa reset via email link tanpa admin intervensi. Menutup gap "Password reset (post-MVP)" di P-012.

## Scope
In:
- Migration `password_reset_tokens` (id, user_id FK RESTRICT, token_hash, expires_at, used_at nullable, created_at) — raw token TIDAK PERNAH disimpan, hanya sha256 hash-nya (sama prinsip API token P-013)
- `internal/pkg/mailer`: `Sender` interface `Send(ctx, to, subject, body) error` + log-based impl default (pattern sama seperti retraining notifier P-083 — logger dulu, real SMTP provider nanti; jangan block MVP nunggu email provider)
- `POST /api/v1/auth/forgot-password` `{email}` → **selalu** 202 generic response terlepas email exist/status akun (no user enumeration) — kalau user ada & active, generate token random 32 byte (`crypto/rand`), hash, simpan, kirim via mailer link `{FRONTEND_URL}/reset-password?token=...`
- Token TTL pendek (30 menit), single-use (`used_at` set saat consume, token dipakai 2x → invalid)
- `POST /api/v1/auth/reset-password` `{token, new_password}` → validate hash+expiry+belum-used → hash password baru argon2id → set `used_at` → **revoke semua refresh token family user itu** (mitigasi: kalau attacker punya session lama, reset password harus putus semua sesi lain, bukan cuma ganti password)
- Rate limit `forgot-password` per-IP pakai `httpserver.RateLimit` yang sudah ada (cegah email-bombing / enumeration brute force)
- Audit log event `password_reset_requested` + `password_reset_completed` — payload TIDAK PERNAH include token mentah (ikuti aturan connector/secret module: credential never in audit payload)
- Config baru: `AIFORGE_FRONTEND_URL` (buat compose reset link), `AIFORGE_PASSWORD_RESET_TOKEN_TTL` (default 30m) — dokumentasikan di `docs/LOCAL_DEV.md`
- OpenAPI: 2 path baru di tag `Auth` (`ForgotPasswordRequest`, `ResetPasswordRequest` schema), regenerate `pnpm api:gen`
- FE: `/forgot-password` page (email input → generic "check your email" message) + `/reset-password?token=` page (new password + confirm, submit → redirect login), link dari halaman login existing

Out:
- Real SMTP/SES/provider integration (log mailer cukup buat MVP, sama kayak retraining notifier)
- SSO password reset (SSO org password login sudah disabled per P-084, gak relevan)
- MFA-gated reset
- Email verification saat register (beda concern, out of scope)

## Tasks
- [x] Migration `0038_password_reset_tokens.up/down.sql`
- [x] `internal/pkg/mailer` package + log impl
- [x] Repository: create token, find by hash (unexpired+unused), mark used
- [x] Service: `ForgotPassword(email)` (generic response, no leak), `ResetPassword(token, newPassword)` (validate + revoke refresh family)
- [x] HTTP handlers `POST /auth/forgot-password`, `POST /auth/reset-password` (public route, skip auth middleware sama kayak /auth/login)
- [x] Wire `httpserver.RateLimit` di forgot-password route
- [x] Config `FrontendURL`, `PasswordResetTokenTTL` + wiring cmd/aiforge + doc di LOCAL_DEV.md
- [x] Audit log integration (async pattern §6.6, no token in payload) — otomatis lewat generic audit middleware yang sudah ada, tidak perlu kode tambahan
- [x] OpenAPI schema+paths + `pnpm api:gen`
- [x] FE pages forgot-password/reset-password + link di login page
- [x] Tests: unit (service: valid/expired/used/wrong-token, no-enum on unknown email), HTTP, repo integration (real Postgres), FE component test

## Acceptance Criteria
- [x] `forgot-password` return 202 sama persis buat email exist maupun tidak (timing/response gak leak)
- [x] Reset link token expired (>30m) → reset ditolak dengan error jelas
- [x] Token dipakai 2x → kedua kalinya ditolak
- [x] Reset password sukses → semua refresh token lama user itu revoked (login ulang wajib)
- [x] Password baru di-hash argon2id, minimum length sama kayak register (§ P-012 minPasswordLength)
- [x] Rate limit aktif di forgot-password endpoint
- [x] Audit log tercatat tanpa token mentah di payload
- [x] `go build`/`vet`/`test` + `openapi-lint` + web `tsc`/`vitest` green

## Notes
Ikuti pola existing:
- Token hash-only storage = pola sama P-013 API token.
- Mailer log-only = pola sama P-083 retraining notifier ("notifier logger dulu, real channel post-MVP") — jangan block plan ini nunggu keputusan email provider.
- Revoke refresh family saat reset = extend mekanisme theft-detection P-012 yang udah ada (`refresh_tokens` family_id/status), tinggal panggil revoke-by-user bukan revoke-by-family.
- No-enumeration response harus generic di level HTTP maupun timing kasar (jangan short-circuit sebelum hash lookup kalau bisa dihindari) — ini eksplisit karena docs/25-security.md udah nekenin login rate-limit & no-leak pattern (P-012 "wrong password → 401 no-leak" jadi precedent).

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-15 | TODO | Plan dibuat. Gap dari P-012 (password reset eksplisit post-MVP). Belum ada mailer infra di repo — plan ini yang pertama introduce `internal/pkg/mailer`. |
| 2026-07-15 | DONE | Implemented. Migration `0038_password_reset_tokens` (token_hash unique, ON DELETE CASCADE like refresh_tokens). `internal/pkg/mailer` (Sender interface + LogSender, same "notifier logs, real channel post-MVP" posture as P-083). `user` module extended: `ForgotPassword`/`ResetPassword` on Service, `CreatePasswordResetToken`/`ResetPassword` on Repository (the latter is one transaction: validate token FOR UPDATE → update password_hash → mark token used → revoke every active refresh_tokens row for the user — mirrors CreateWithOrg's tx pattern). Raw token = 32 random bytes hex via crypto/rand, only its SHA-256 hash persisted (mirrors api_token/P-013). ForgotPassword always returns nil (202 at HTTP layer) for unknown/inactive accounts — malformed email is the one case that still 422s, since format rejection doesn't leak account existence. ResetPassword collapses not-found/used/expired into one `invalid or expired reset token` (401). HTTP: forgot-password route gets its own `httpserver.RateLimit(0.2, 5)` on top of the server-wide limiter. Config: `AIFORGE_FRONTEND_URL` (default `http://localhost:5173`), `AIFORGE_PASSWORD_RESET_TOKEN_TTL` (default 30m). Audit needed zero new code — the existing generic audit middleware (P-015) already derives `auth.forgot-password`/`auth.reset-password` from the route and only ever logs `{method,path,status}`, so the token can't leak into it by construction; confirmed live via `SELECT action, details FROM audit_logs`. OpenAPI: `Auth` tag gains 2 paths + 3 schemas (`ForgotPasswordRequest/Response`, `ResetPasswordRequest`), `make openapi-lint` clean, `pnpm api:gen` regenerated. FE: `web/src/features/auth/session.ts` gains `forgotPassword`/`resetPassword`; new `/forgot-password` and `/reset-password` pages (generic "check your email" state, missing-token guard, password-confirmation match, 401 → "invalid or expired" message); "Forgot password?" link added to `LoginPage`. Verified: `go build`/`vet`/`test ./...` green repo-wide against real Postgres (migration 0038 up/down/up clean); web `tsc -b`/`eslint` (0 new warnings, 3 pre-existing)/`vite build`/`vitest` green (289 tests, +6 new). **Driven live end-to-end** against the real stack (register → forgot-password known+unknown email produce byte-identical 202 bodies → token pulled from the log-mailer's stdout line → reset-password 204 → old password 401s, new password 200s → pre-reset refresh token now 401s "reuse detected" (revoked) → replaying the consumed reset token 401s → forgot-password rate limit hit 429 after 5 requests) — confirmed via `audit_logs` query that both events recorded with no token in `details`. |
