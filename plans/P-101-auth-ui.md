# P-101 — Auth UI

- Milestone: FE
- Status: DONE
- Dependencies: P-012, P-013, P-100
- Doc Ref: docs/27-ui-ux-guidelines.md
- Started: 2026-07-08
- Finished: 2026-07-08

## Goal
Login & token management UI.

## Scope
In:
- login page
- refresh token handling
- logout
- /me profile
- API tokens list/create/revoke
Out:
- SSO UI (di P-084)

## Tasks
- [x] login form (RHF + Zod)
- [x] token store (Zustand)
- [x] refresh token handling
- [x] profile page (/me)
- [x] tokens page (list/create/revoke)
- [x] logout flow
- [x] tests

## Acceptance Criteria
- [x] login → redirect ke app
- [x] tokens CRUD
- [x] logout clears state

## Notes
Token disimpan di memory + sessionStorage (bukan localStorage) untuk mitigasi XSS.

Keputusan implementasi:
- Token store + refresh handling + logout helper sudah dibangun di P-100 (`stores/auth.ts`, `api/client.ts`, `features/auth/session.ts`); P-101 memakai & mengujinya.
- `RequireAuth` route guard: tanpa access token → redirect `/login` (menyimpan `location.from`, dikembalikan setelah login sukses).
- LoginPage: RHF + zodResolver, inline validation on blur, error 401 → "Invalid email or password"; sudah login → redirect `/`.
- ProfilePage: TanStack Query `GET /me`, sinkron user ke auth store.
- TokensPage: list (empty state per docs/27), create via Radix Dialog (name + scopes read/write), plaintext ditampilkan sekali dengan tombol copy, revoke dengan confirmation dialog (destructive per docs/27), invalidate query setelah mutasi.
- API client pindah ke absolute `baseUrl` (window.location.origin) karena undici Request menolak relative URL saat test.
- Tests (vitest + Testing Library, fetch di-stub): auth store (persist ke sessionStorage, bukan localStorage), interceptor (attach bearer, 401→refresh→retry, refresh gagal→clear, login 401 tanpa refresh), LoginPage (validasi, sukses→redirect, 401→error), TokensPage (list/create-plaintext-once/revoke+confirm), App routing (unauthenticated→login).

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-08 | DOING | Mulai auth UI. |
| 2026-07-08 | DONE | 16 tests green; lint + build pass. |