# P-019 — Email Verification on Register

- Milestone: M1
- Status: DONE
- Dependencies: P-012 (user accounts/login), P-017 (mailer + token pattern), P-109 (self-serve register/provision)
- Doc Ref: docs/20-user-management.md, docs/25-security.md
- Started: 2026-07-18
- Finished: 2026-07-18

## Goal
Register wajib verifikasi email dulu sebelum bisa login. Saat register: kirim link verifikasi ke email → user klik link → akun terverifikasi. User yang belum terverifikasi TIDAK bisa login. Menutup gap "Email verification saat register" yang di-out-of-scope di P-017.

## Design decisions (locked)
- **Verification adalah kolom `email_verified_at`, BUKAN status baru.** `status` tetap untuk lifecycle akun (active/suspended/deactivated); verifikasi orthogonal — user verified masih bisa disuspend. Login return error code distinct `EMAIL_UNVERIFIED` (403) supaya FE bisa tampilkan "resend verification" alih-alih pesan generic "not active".
- **Gate di LOGIN, bukan di register response.** Register tetap provision org + workspace + auto-subscribe dalam satu tx seperti sekarang (P-109/P-190 tak berubah) dan return 201. User dibuat *unverified*; blokir baru terjadi saat login.
- **Existing users di-auto-verify saat migrasi** (`email_verified_at = created_at`) — mereka sudah pernah login, tidak boleh terkunci. Hanya registrasi BARU yang butuh verifikasi.
- **Google OAuth users auto-verified** — Google sudah memverifikasi email; set `email_verified_at = now()` di create path, jangan gate ulang.
- Token security meniru persis model reset-token P-017 (sudah di-harden): raw 256-bit token, hanya sha256 hash disimpan, plaintext dikirim sekali & tak pernah dipersist, single-use `used_at`, TTL pendek, rate-limit per-IP, no user enumeration.

## Scope
In:

### Backend
- **Migration `0046_email_verification.up.sql`**:
  - `ALTER TABLE users ADD COLUMN email_verified_at timestamptz;` (nullable = unverified)
  - Backfill existing: `UPDATE users SET email_verified_at = created_at;` (jangan kunci akun lama)
  - Tabel `email_verification_tokens` — bentuk identik `password_reset_tokens` (0038): `id uuid PK gen_random_uuid()`, `user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE`, `token_hash text NOT NULL UNIQUE` (sha256), `expires_at timestamptz NOT NULL`, `used_at timestamptz`, `created_at timestamptz NOT NULL DEFAULT now()` + index `user_id`
  - Down: drop tabel + drop kolom
- **`user` module** (`model.go`/`repository.go`/`service.go`):
  - `User.EmailVerifiedAt *time.Time` (json `email_verified_at`)
  - `Register`: setelah `CreateWithOrg`, generate verification token (`randHex(32)`) + kirim email link `{FRONTEND_URL}/verify-email?token=...`. Provisioning tak berubah. Best-effort email send (log-and-continue, seperti ForgotPassword) — tapi kegagalan create token jangan menggagalkan register secara silent; user bisa resend.
  - `Service.VerifyEmail(ctx, rawToken)`: atomic consume (set `used_at` + set `users.email_verified_at=now()` dalam satu query/tx, pola sama `ResetPassword`). Token missing/used/expired → error generic (no enumeration).
  - `Service.ResendVerification(ctx, email)`: jika user ada & belum verified → token baru + email; selalu return nil (no enumeration). Jika sudah verified → no-op diam.
  - `Login`: SETELAH cek password (jangan sebelum — supaya verified-status tak bisa diprobe tanpa credential valid), tambah gate `if u.EmailVerifiedAt == nil → domerr.CodeEmailUnverified` (403).
  - Social create path (`CreateUserWithIdentityAndOrg`): set `email_verified_at = now()`.
  - `SetEmailVerificationTokenTTL(d)` setter, default 24h.
- **`domerr` + `http_error.go`**: kode baru `EMAIL_UNVERIFIED` → HTTP 403.
- **`user/http.go` `MountPublicRoutes`**:
  - `POST /auth/verify-email` `{token}` → 204
  - `r.With(httpserver.RateLimit(0.2,5)).Post("/auth/resend-verification", …)` `{email}` → 202 generic message
- **`main.go`**: wire `SetEmailVerificationTokenTTL(cfg.EmailVerificationTokenTTL)`.
- **Config**: `AIFORGE_EMAIL_VERIFICATION_TOKEN_TTL` (default 24h) — dokumentasikan di `docs/LOCAL_DEV.md`.
- **Audit** (jika register/login sudah teraudit): event `email_verification_sent` + `email_verified` — payload TIDAK PERNAH include raw token.
- **OpenAPI**: 2 path baru tag `Auth` (`VerifyEmailRequest`, `ResendVerificationRequest`), tambah `EMAIL_UNVERIFIED` ke enum error code, `email_verified_at` ke schema `User`. Regenerate `pnpm api:gen`.

### Frontend
- **`session.ts`**:
  - `register()`: **hapus auto-login**. Pada 201 return `{ ok:true, email }` — TIDAK set context, TIDAK buat session.
  - `login()`: tangani 403 `EMAIL_UNVERIFIED` → return `{ ok:false, needsVerification:true, message }`.
  - Tambah `verifyEmail(token)` dan `resendVerification(email)`.
- **`RegisterPage.tsx`**: sukses → tampilkan state "Check your email" (email + tombol resend), bukan navigate ke dashboard.
- **`VerifyEmailPage.tsx` baru** (route `/verify-email`): baca `?token=`, panggil `verifyEmail`, sukses → "Continue to sign in", gagal → "link invalid/expired" + form resend. Struktur meniru `ResetPasswordPage.tsx`.
- **`LoginPage.tsx`**: saat `needsVerification` tampilkan notice "Verify your email" + tombol resend, bukan error generic.
- **Router**: daftarkan route `/verify-email`.

Out:
- Real SMTP/SES provider (LogSender cukup, sama posture P-017)
- Defer provisioning ke waktu verify (org/workspace tetap dibuat saat register — keputusan terkunci)
- MFA / re-verification saat ganti email (email change flow beda concern)
- Verifikasi untuk akun yang dibuat admin (platform_admin create user) — di luar self-serve register

## Acceptance criteria
- Register akun baru → user `email_verified_at IS NULL`, org+workspace tetap ter-provision, email verifikasi terkirim (terlihat di LogSender), TIDAK ada session yang dikembalikan.
- Login sebelum verify → 403 `EMAIL_UNVERIFIED`; setelah klik link verify → login sukses.
- Klik link verify sukses → `email_verified_at` terisi; klik link kedua kali → error generic (single-use); link expired → error generic.
- Resend verification → email baru terkirim; email tak dikenal / sudah verified → response generic sama (no enumeration).
- Google login user → langsung verified, tak pernah kena gate.
- Existing users pasca-migrasi → tetap bisa login (auto-verified).
- Password login gate: verified-status tak bisa diprobe tanpa password benar.
- `make openapi-lint` clean; `pnpm api:gen` regenerated; Go + web suite hijau.

## Test plan
- Unit (BE): register issues token + no session; login blocks unverified; verify flips + single-use; expired/used/unknown → generic; resend no-enumeration; social user auto-verified.
- Integration (real PG, skip tanpa `AIFORGE_DB_DSN`): migrasi up/down, backfill existing→verified, token round-trip, atomic single-use consume.
- FE (vitest): `VerifyEmailPage.test.tsx`; update `RegisterPage.test.tsx` (no auto-login → check-email state); `LoginPage.test.tsx` (unverified path + resend).

## Status Log

**2026-07-18 — Built + verified (BE + FE).**

Backend:
- Migration `0046_email_verification` — `users.email_verified_at` col + `email_verification_tokens` table (mirrors `0038`) + backfill `email_verified_at = created_at` for existing users. Verified up/down/up on live `pgvector/pgvector:pg16`; backfill confirmed on a pre-existing row (verified = created_at).
- New domain code `CodeEmailUnverified` → HTTP 403 `EMAIL_UNVERIFIED` (`errors.go` + `http_error.go`).
- Config `AIFORGE_EMAIL_VERIFICATION_TOKEN_TTL` (default 24h), wired in `main.go` via `SetEmailVerificationTokenTTL`.
- `user` module: `Register` now issues a verification token + emails the link (best-effort, account already committed) and leaves the user unverified; `VerifyEmail(token)` (atomic single-use consume, `COALESCE` so re-verify never moves the timestamp); `ResendVerification(email)` (no-enumeration: unknown/already-verified → same no-op); `Login` gains the gate **after** the password check (`email_verified_at == nil` → `EMAIL_UNVERIFIED`), so verified-status can't be probed without valid creds.
- Social path: Google sign-up sets `email_verified_at = now()`; linking a verified Google identity to an existing unverified account also marks it verified (`MarkEmailVerified`) — a provider-verified email proves ownership, so those users never hit the gate.
- HTTP: `POST /auth/verify-email` (204) + `POST /auth/resend-verification` (202, rate-limited 0.2/5 like forgot-password).
- OpenAPI: `verify-email`/`resend-verification` paths + `VerifyEmailRequest`/`ResendVerificationRequest`/`ResendVerificationResponse` schemas + `email_verified_at` on `User` + 403 on login. `make openapi-lint` clean; `pnpm api:gen` regenerated (+121 lines).
- Tests: 10 new service tests (unverified-blocks-login, wrong-password-still-401-not-unverified, verify→login, single-use, expired, unknown/empty, resend fresh link, resend no-enumeration, register-unverified-sends-link). Existing register→login tests adjusted to verify first (`verifyUser` fake helper); the two forgot-password mail-count tests attach the mailer only after register so the verification email doesn't pollute the count. `go build`/`go vet`/`go test ./...` green repo-wide (0 FAIL).

Frontend:
- `session.ts`: `register()` no longer auto-logs-in (returns `{ok,email}`); `login()` maps 403 `EMAIL_UNVERIFIED` → `{needsVerification:true}`; new `verifyEmail`/`resendVerification`. `errorCode()` helper added to `api/client.ts`.
- `RegisterPage` → "check your email" state (email + resend) instead of navigating into the app.
- New `VerifyEmailPage` (`/verify-email?token=`) — verifies on mount (StrictMode double-invoke guarded), success → continue-to-sign-in, invalid/expired/missing → resend form.
- `LoginPage` → amber "email not verified" notice + resend button on the unverified path.
- Route registered in `App.tsx`.
- Tests: new `VerifyEmailPage.test.tsx` (3), updated `RegisterPage.test.tsx` (check-email, asserts no auto-login), new unverified-login test in `LoginPage.test.tsx`. web `tsc -b`/`vite build`/`eslint` (5 pre-existing warnings, 0 errors)/`vitest` green (328 tests).

Deferred (unchanged from plan): admin-created accounts (out of self-serve scope). Not driven in a browser.

**Follow-up (same session) — real SMTP delivery wired.** `mailer.SMTPSender` added (`net/smtp`, zero-dep): dials per-Send, auto-selects TLS mode by port (465 = implicit TLS; 587/2525/25 = STARTTLS upgrade), PLAIN auth only ever sent over TLS (refuses to send credentials on a relay that offers no STARTTLS), RFC 5322 message with Date + domain-scoped Message-ID for deliverability. Config gains `AIFORGE_SMTP_{HOST,PORT,USERNAME,PASSWORD,FROM}` (port default 587); `main.go` uses SMTPSender when `AIFORGE_SMTP_HOST` is set, else `LogSender` (dev/CI unchanged). Env added to `.env.vps(.example)` + `deploy/vps/make-env.sh` (optional prompt) + documented in `docs/LOCAL_DEV.md`. Tests: `mailer_test.go` — buildMessage header/CRLF format, Message-ID domain, and a fake in-process SMTP server proving the EHLO→MAIL→RCPT→DATA wire path. `go test ./...` green (0 FAIL). Live-tested against the RuangMail relay: its transactional endpoint is `smtp.ruangmail.com:2525`, which advertises `AUTH LOGIN PLAIN` but **no STARTTLS** (587/465 are not served). Added `AIFORGE_SMTP_ALLOW_INSECURE` (default false) + an `insecurePlainAuth` (SASL PLAIN without net/smtp's TLS guard) so a no-TLS relay can be used as a conscious opt-in; the secure default still refuses to send credentials un-encrypted. With it enabled, a real send got fully through connect→AUTH→MAIL→RCPT→DATA and was rejected only at the provider by `553 Sender address not authorized: noreply@pradra.com` — i.e. the wire path + auth are proven; the remaining step is provider-side: authorize/verify the sender domain (`pradra.com`) in the RuangMail panel and add their SPF/DKIM DNS records. Not driven in a browser.
