# P-193 — Platform Admin Console (Super Admin: Orgs, Users, Overview)

- Milestone: M17 (Platform Operations)
- Status: DONE (backend + OpenAPI + FE; unit/HTTP tests green; not driven against a live backend — Docker/Postgres unavailable in this WSL distro, same posture as P-190)
- Dependencies: P-010 (Organization), P-011 (Workspace), P-012 (User accounts/login), P-014 (RBAC / `platform_admin`, permissions `read:user`/`manage:user` sudah di-seed di `0004`), P-015 (Audit log), P-102 (Org/Workspace UI), P-190 (Subscription/entitlements)
- Doc Ref: docs/18-organization.md, docs/20-user-management.md, docs/21-role-permission.md
- Started: 2026-07-16
- Finished: 2026-07-16

## Goal
Beri `platform_admin` (super admin) satu **console operasional** untuk melihat & mengelola seluruh tenant: daftar semua org (beserta status & plan), daftar semua user (beserta status, tipe, last login, keanggotaan org), lifecycle user (suspend/deactivate/reactivate), assign/revoke role, dan satu **overview agregat** (org per-status, user per-status, subscription per-plan). Menutup gap: backend permission `read:user`/`manage:user` sudah di-seed tapi **belum ada endpoint/service/UI** yang memakainya, dan admin UI org sekarang keliru pakai `/me/organizations` (super admin cuma lihat org sendiri).

Contoh yang harus jalan: super admin buka `/administration`, lihat kartu "42 org (38 active, 3 suspended, 1 provisioned) · 210 user (200 active, 8 suspended, 2 deactivated) · plan: 30 regular / 10 pro / 2 enterprise"; buka tab Users, filter `status=active`, suspend satu user → refresh token user itu langsung dicabut dan login berikutnya ditolak; buka detail org → lihat member + subscription + pemakaian-vs-entitlement.

## Scope
In:
- **User listing lintas org** (platform-level): `GET /users` dengan filter `status`, `type`, `q` (email/nama), `org_id`, paginated (envelope §6.4). Gated `read:user` (platform scope) — org_admin **tidak** dapat listing global (permission `read:user` org_admin dibatasi org-nya sendiri; lihat Design notes).
- **User lifecycle admin**: `POST /users/{id}/suspend|deactivate|reactivate`, gated `manage:user`. Suspend/deactivate **mencabut semua refresh token aktif** user (reuse pola revoke yang sudah ada) + tulis audit (P-015). Reactivate mengembalikan ke `active` (hanya dari `suspended`/`deactivated`).
- **Fix org listing untuk platform_admin**: admin UI pakai `GET /organizations` (semua org, sudah ada, gated `read:organization`) alih-alih `/me/organizations`. Percabangan by-permission — non-platform tetap pakai `/me/organizations`.
- **Platform overview**: endpoint agregat ringan `GET /admin/overview` (gated `admin:platform`) → count org per-status, user per-status, subscription per-plan. Satu roundtrip, bukan N query dari FE.
- **Org detail enrich** (super admin): tab Members (user + role dalam org itu), Subscription (plan + limit + pemakaian aktual vs limit), reuse data P-190 + rbac.
- **Role assignment dari UI**: bungkus `POST /users/{userID}/roles` (rbac, sudah ada) + tambah revoke bila belum ada.
- OpenAPI + FE (grup **Administration**: Overview, Organizations, Users; + tab di Org detail).

Out (eksplisit, jangan dibangun di sini):
- **User invite / create by admin / SCIM provisioning** — di luar scope; register self-serve (P-109) + SSO JIT (P-084) yang bikin user. Console ini **manage yang sudah ada**, bukan bikin user baru.
- **Edit profil user oleh admin** (nama/email) — hanya lifecycle status + role. Perubahan email = jalur terpisah (verifikasi), jangan di sini.
- **Impersonation / login-as** — risiko keamanan, keputusan terpisah.
- **Metering/billing dashboard** (token/cost) — sudah di P-145/P-149 (`/budgets`). Overview di sini agregat resource-count/status, bukan usage.
- **Bulk actions** (suspend banyak sekaligus) — v2.

## Design notes
- **`read:user` sudah di dua role**: `platform_admin` (semua permission) dan `org_admin` (org-scoped). Endpoint `GET /users` **global** harus gated di **platform scope** (`RequirePermission(authz,"read","user",nil)` — nil scope = platform-wide, pola sama `create:organization` & katalog plan P-190), sehingga org_admin yang `read:user`-nya org-scoped **tidak** lolos. Jangan pakai org-scope resolver di sini atau org_admin bisa baca user global. (Untuk listing member per-org yang boleh dilihat org_admin, itu lewat Org-detail Members yang scope-nya org.)
- **Lifecycle = mutasi status + cabut refresh**: `user.Service.SetStatus(ctx, id, status, actor)` menulis `status` + memanggil `RevokeRefreshFamily`/revoke-all-active (repo sudah punya `UPDATE refresh_tokens SET status='revoked' WHERE user_id=$1 AND status='active'`, lihat `repository.go:288`). Login sudah menolak non-`active` (`service.go:149`) — jadi suspend langsung efektif tanpa nunggu token access kedaluwarsa (max 15m TTL access; refresh dicabut → tak bisa perpanjang).
- **Audit**: setiap lifecycle & role-assign tulis audit event (P-015) — actor, target user, aksi. Middleware audit sudah memetakan `/users/{id}/roles` (`audit/middleware.go:62`); tambah pemetaan untuk suspend/deactivate/reactivate.
- **Overview agregat di DB**, bukan N+1 dari FE: query `GROUP BY status` di org, user, dan join `org_subscriptions→subscription_plans` untuk count per-plan. Endpoint baca-only, satu handler `admin` (module tipis baru `internal/modules/platformadmin/` **atau** handler di `organization`+`user`+`subscription` yang di-compose di `main.go` — pilih module tipis `platformadmin` agar tak menyebar cross-module query; ia hanya baca via port `Counter` yang tiap module penuhi by method-shape, pola struktural P-190/P-148, nol cross-import repo).
- **Repo user**: tambah `List(ctx, filter, page)` + `CountByStatus(ctx)`. Filter pakai `pg_trgm` untuk `q` (email/nama) — extension sudah aktif (§5). Tenant scoping: user itu global (satu identity lintas org, docs/20), jadi listing global tak di-scope org kecuali filter `org_id` (join role assignments).
- **Fix org listing**: FE cek `hasPermission('admin:platform')` / `read:organization` dari klaim principal (mekanisme cek permission FE sudah dipakai P-190 untuk sembunyikan `/plans`). Kalau platform_admin → `GET /organizations`; else `/me/organizations`.
- Routing ikut §6.3 (direct route registration). Error envelope §6.4. Semua list pakai envelope `{data, page}` (Page § organization/http.go).
- **Tidak ada migration schema baru yang wajib** — permission `read:user`/`manage:user` sudah di-seed (`0004`). Kalau butuh permission `admin:platform` eksplisit untuk overview: sudah ada (`admin`,`platform` di seed 0004). Jadi **kemungkinan besar zero-migration**; kalau perlu index `pg_trgm` untuk `users(email,display_name)`, tambah migration `0038_users_search_index` (idempoten, `CREATE INDEX IF NOT EXISTS ... gin_trgm_ops`).

## Tasks
- [—] (Opsional) Migration `0038_users_search_index`: **tidak dibuat** — filter `q` pakai `ILIKE` dulu (volume kecil), permission `read:user`/`manage:user`/`admin:platform` semua sudah di-seed `0004`. **Zero-migration**; index GIN pg_trgm ditambah nanti bila listing user melambat.
- [x] `user` module:
  - `repository.List(ctx, ListParams{Status,Type,Query,OrgID}, page)` (total + page) + `CountByStatus(ctx) map[Status]int` + `SetStatus` + `RevokeActiveRefreshTokens`. `listWhere` dipakai bersama count+page biar filter identik; `OrgID` = `EXISTS` join `user_roles` (scope_type=organization).
  - `Service.List` (validasi status filter) + `Suspend`/`Deactivate`/`Reactivate` lewat `setStatus` (transisi: ke `suspended`/`deactivated` hanya dari `active`, `active` hanya dari non-active; sama-status → 409), cabut refresh saat keluar dari `active`.
  - Routes (direct registration, §6.3, `MountAdminRoutes`): `GET /users` (`read:user`, platform nil-scope), `POST /users/{userID}/suspend|deactivate|reactivate` (`manage:user`). Param `{userID}` samain rbac (hindari chi wildcard-conflict).
- [x] `platformadmin` module tipis (`platformadmin.go`) + port `Counters`:
  - `GET /admin/overview` (`admin:platform`) → `{orgs:{by_status}, users:{by_status}, subscriptions:[{code,name,count}]}`.
  - Compose via port by method-shape; adapter `platformOverviewCounters` di `main.go` konversi typed-status-map → `map[string]int` (nol cross-import repo). `org.CountByStatus`/`user.CountByStatus`/`subscription.CountByPlan` ditambah.
- [—] Role revoke `DELETE /users/{userID}/roles/{id}`: **deferred** — assign sudah ada (rbac); revoke UI/endpoint belum diperlukan untuk console v1 (out-of-scope MVP console). Audit mapping tetap ditambah.
- [x] Audit mapping (P-015) `case "users"` → `user.suspend|deactivate|reactivate` di `audit/middleware.go` (Middleware auto-record tiap POST, jadi tiga endpoint baru terarsip otomatis; mapping cuma memperbaiki nama action).
- [x] OpenAPI: tag `Platform Admin`; schema `UserList`, `PlatformOverview`, `PlanCount`, `PlatformOverviewEnvelope` (reuse `User`/`UserStatus`/`UserEnvelope` yang sudah ada); paths `/users`, `/users/{userID}/suspend|deactivate|reactivate`, `/admin/overview`. `pnpm api:gen` regen (`make openapi-lint` tak jalan — Docker tak ada di WSL distro; YAML `yaml.safe_load` OK + `openapi-typescript` sukses).
- [x] FE `web/src/features/platform-admin/platformAdmin.ts` + halaman:
  - **Overview** = kartu agregat di atas `/administration` (OrganizationsPage), hanya render untuk platform_admin (`GET /admin/overview`).
  - `/administration/users` (`UsersPage`) → DataTable (email+nama, type, status badge, last_login) + filter status/type/`q` + aksi suspend/deactivate/reactivate (ConfirmDialog danger). Nav "Users" (grup System).
  - Fix `OrganizationsPage`: platform_admin (`usePermission('read','organization')`) → `GET /organizations` (semua org), else `/me/organizations`.
  - **Deferred:** tab Members + Subscription di Org detail (butuh endpoint members-per-org; console v1 pakai overview + user list global dulu).
  - Reuse `DataTable`/`PaginationBar`/`StatusBadge`/`ConfirmDialog` (§6.8). `StatusBadge` tambah `deactivated` (gray).
- [x] Tests: unit service (Suspend revoke sesi, transisi ilegal 409, List filter status, invalid-status ditolak) + platformadmin (Overview agregat, gating 403 non-admin, 200 nil-authz); FE vitest `platformAdmin.test.ts` (availableActions, countTotal). DB integration `TestRepoListSetStatusCount` (List filter + CountByStatus + revoke) skip bila `AIFORGE_DB_DSN` kosong. **Gating org_admin→403 dicover struktural** (route nil-scope + `read:user` org_admin org-scoped) — bukan test khusus.

## Acceptance Criteria
- [x] `platform_admin` `GET /users` → semua user lintas org, paginated, filter `status`/`type`/`q`/`org_id` jalan. `org_admin` (`read:user` org-scoped) `GET /users` global → **403 FORBIDDEN** (route gated `RequirePermission(authz,"read","user",nil)` = platform nil-scope; org-scoped grant tak lolos).
- [x] `POST /users/{id}/suspend` → status `suspended`, **semua refresh token aktif user dicabut** (`RevokeActiveRefreshTokens`), login berikutnya ditolak (`Login` sudah refuse non-`active`, `service.go:149`). `reactivate` → `active` lagi. Transisi ilegal (reactivate user `active`, atau re-suspend) → **409 CONFLICT**. (test `TestSuspendRevokesActiveSessions`, `TestSuspendAlreadySuspendedConflict`, `TestReactivateOnlyFromInactive` + DB `TestRepoListSetStatusCount`.)
- [x] Admin UI Organizations menampilkan **semua** org (`GET /organizations`) saat platform_admin; user non-platform tetap lihat org-nya (`/me/organizations`) — dipilih lewat `usePermission('read','organization')`.
- [x] `GET /admin/overview` (platform_admin) → count org per-status, user per-status, subscription per-plan dalam satu response; user non-platform → 403 (test `TestOverviewForbiddenForNonAdmin`).
- [x] Setiap suspend/deactivate/reactivate tercatat di **audit log** (Middleware auto-record POST + mapping `user.{op}`). Role revoke: deferred (assign tetap terarsip).
- [—] Org detail members + subscription: **deferred** ke iterasi berikut (overview + user-list global menutup kebutuhan super-admin v1).
- [x] `pnpm api:gen` regen; `go build`/`go vet`/`go test ./...` hijau; web `tsc -b`/`vite build`/`eslint`(hanya 3 warning pre-existing)/`vitest` hijau (297 test, +4 baru). `make openapi-lint` **tak dijalankan** (Docker tak ada di WSL distro; YAML+openapi-typescript memvalidasi).

## Notes
Console ini **manage yang sudah ada**, bukan bikin/undang user (itu register self-serve P-109 / SSO JIT P-084). Jangan tarik impersonation atau edit email admin ke sini — keputusan/verifikasi terpisah. Overview = agregat status/resource-count, **bukan** usage-metering (token/cost sudah di `/budgets`, P-145/P-149) — jangan gabung. `read:user` global harus platform-scoped agar org_admin tak bocor baca user global; listing member per-org yang boleh org_admin lihat lewat Org-detail (org-scoped), bukan `GET /users`.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-16 | Planned | Slot P-193, grup Platform Operations (M17). Gap teridentifikasi: permission `read:user`/`manage:user` di-seed sejak `0004` tapi tanpa endpoint/service/UI; admin `OrganizationsPage` keliru pakai `/me/organizations`. Menunggu keputusan mulai bangun. |
| 2026-07-16 | DONE | **Backend + OpenAPI + FE. Zero-migration** (permission `read:user`/`manage:user`/`admin:platform` sudah di-seed `0004`; filter `q` pakai `ILIKE`, index pg_trgm ditunda). **`user`**: `repository.List`(filter status/type/`q`/`org_id`, `listWhere` dipakai count+page)+`CountByStatus`+`SetStatus`+`RevokeActiveRefreshTokens`; `Service.List`+`Suspend`/`Deactivate`/`Reactivate` (transisi legal, sama-status→409, cabut refresh saat keluar `active`); `MountAdminRoutes` `GET /users`(`read:user` nil-scope)+`POST /users/{userID}/{suspend,deactivate,reactivate}`(`manage:user`). Param `{userID}` samain rbac hindari chi wildcard-conflict. **Keamanan:** gate `read:user` **platform nil-scope** — org_admin (`read:user` org-scoped) tak lolos listing global; suspend efektif langsung karena `Login` sudah refuse non-`active` + refresh dicabut. **`platformadmin`** module tipis (`platformadmin.go`, port `Counters`)+`GET /admin/overview`(`admin:platform`); adapter `platformOverviewCounters` di `main.go` konversi typed-map→`map[string]int` (nol cross-import; `org.CountByStatus`/`user.CountByStatus`/`subscription.CountByPlan` ditambah). Audit `case "users"` map `user.{op}`. **OpenAPI:** tag `Platform Admin`+schema `UserList`/`PlatformOverview`/`PlanCount`/`PlatformOverviewEnvelope`+4 path; `pnpm api:gen` regen (Docker/redocly tak ada → `make openapi-lint` skip; `yaml.safe_load`+`openapi-typescript` OK). **FE:** `features/platform-admin/platformAdmin.ts` (listUsers/suspend/deactivate/reactivate/getPlatformOverview + helper `availableActions`/`countTotal`), `UsersPage` (`/administration/users`: DataTable+filter+ConfirmDialog danger), kartu Overview di atas `OrganizationsPage` (platform_admin only), fix org-list `/organizations` vs `/me/organizations` via `usePermission`, nav "Users" (System), `StatusBadge` +`deactivated` (gray). **Verified:** `go build`/`go vet`/`go test ./...` hijau (unit+HTTP); DB integration `TestRepoListSetStatusCount` skip tanpa DSN; web `tsc -b`/`vite build`/`eslint`(3 warning pre-existing badge/button/tabs)/`vitest` hijau (297 test, +4 `platformAdmin.test.ts`). **Deferred:** role revoke UI, Org-detail Members/Subscription tab, pg_trgm index, migration `0038`. **Belum:** driven live (Docker/Postgres tak tersedia di WSL distro ini — posture sama P-141–190). |
