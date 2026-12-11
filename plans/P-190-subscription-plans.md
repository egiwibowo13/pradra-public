# P-190 — Subscription Plans & Entitlements

- Milestone: M16 (Platform Billing)
- Status: DONE (control plane + OpenAPI + FE; API E2E-driven against live Postgres; not driven in a browser)
- Dependencies: P-010 (Organization), P-013 (Auth/registration), P-014 (RBAC / platform_admin), P-020 (AI Solution), P-021 (AI Capability), P-026 (feature flags pattern, migration 0026)
- Doc Ref: docs/future/10-generative-ai-operating-model.md
- Started: 2026-07-15
- Finished: 2026-07-15

## Goal
Subscription per-org dengan katalog plan yang dikontrol super admin (`platform_admin`), dan **entitlement** (batas maksimum resource per plan) yang ditegakkan saat resource dibuat. User baru register → otomatis subscribe plan default (`regular`). Upgrade plan **berbayar** dilakukan lewat modul payment terpisah (P-191) — plan ini hanya menyediakan seam `ChangePlan`, bukan checkout.

Contoh yang harus jalan: plan `regular` = maksimum **1 AI Solution** dengan **3 AI Capability** per solution; membuat solution ke-2 atau capability ke-4 ditolak `403 PLAN_LIMIT_EXCEEDED` dengan pesan mengarah ke upgrade.

## Scope
In:
- **Katalog plan** (platform-level, bukan org-scoped) di-CRUD oleh `platform_admin`: code, nama, deskripsi, aktif/nonaktif, `is_default` (tepat satu, dipakai auto-subscribe), urutan tampil, harga tampilan opsional (penagihan asli di P-191).
- **Subscription configuration** = `limits` (JSONB) per plan, key ter-whitelist di Go. Absen/null = unlimited. Key awal: `max_solutions`, `max_capabilities_per_solution`, `max_workspaces`, `max_datasets`, `max_deployments`, `max_members`. Menambah key baru tak butuh migration; validasi di whitelist.
- **Org subscription**: satu subscription aktif per org (`org_id` → `plan_id` + status). Auto-dibuat pada registrasi org ke plan `is_default`.
- **Entitlement enforcement**: service `Check(ctx, orgID, limitKey, currentCount)` yang dipanggil modul lain saat create (ai_solution, ai_capability, workspace, dataset, deployment). Over-limit → `403 PLAN_LIMIT_EXCEEDED`.
- **ChangePlan** (ganti plan org): dipanggil oleh `platform_admin` (manual/comp) atau oleh modul payment (P-191) via port. **Tidak** ada self-serve upgrade tanpa pembayaran di plan ini.
- OpenAPI + FE (halaman super-admin katalog plan di Administration + tampilan subscription org + CTA upgrade yang mendelegasi ke payment saat tersedia).

Out (eksplisit, jangan dibangun di sini):
- Proration, siklus penagihan, dunning, trial otomatis berbayar.
- **Usage/metered limits** (token/cost) — sudah ditangani `budget` (P-145). Plan ini adalah **entitlement berbasis jumlah resource**, bukan metering pemakaian. Jangan campur.
- Retroaktif menghapus resource saat limit diturunkan (existing di-grandfather; hanya create baru yang diblok).

## Design notes
- **Decoupling via structural typing** (pola P-148 `secretstore` / P-145 `budget.BudgetGuard`): tiap modul konsumen mendeklarasikan interface lokal kecil (mis. `QuotaGuard { Check(ctx, orgID uuid.UUID, key string, current int) error }`) yang dipenuhi `*subscription.Service` by method-shape. `subscription` tak mengimpor konsumen; konsumen tak mengimpor `subscription`. Wiring di `cmd/aiforge/main.go`. **Konsumen yang menghitung `current`** (ia punya repo-nya sendiri) — `subscription` hanya resolve limit dari plan + membandingkan; nol cross-import repo.
- **Auto-subscribe on register**: `organization.Service.Create` memanggil port `SubscriptionInitializer.EnsureDefault(ctx, orgID)` (pola persis `RoleAssigner` di `user` module P-014). Idempoten.
- **Limit dibaca live dari plan** (via `plan_id`), bukan di-snapshot ke org_subscription — supaya super admin menaikkan limit langsung berlaku ke subscriber. Menurunkan limit tidak menghapus resource existing; hanya `Check` untuk create berikutnya yang gagal.
- **Kode error**: tambah `domerr.CodePlanLimitExceeded` → **HTTP 403** (tetap dalam envelope §6.4; 402 tak dipakai agar konsisten kode standar), map di `internal/pkg/httpserver/http_error.go`. Pesan mengarah ke upgrade. Pola sama seperti P-145 menambah `CodeRateLimited`.
- **Single-default & single-sub invariants** ditegakkan DB, bukan aplikasi (§6.1): partial unique index.
- Routing ikut §6.3 (direct route registration, bukan `r.Route()` prefix bersama). Katalog plan di platform scope (`manage:subscription_plan`); subscription org di `/organizations/{id}/subscription` (org_admin atau platform_admin).

## Tasks
- [x] Migration `0037_subscription_plans`:
  - `subscription_plans` (platform-level, tanpa `org_id`): `id`, `code` unique, `name`, `description`, `limits` jsonb, `is_default` bool, `is_active` bool, `display_price_usd` numeric null, `sort_order` int, `created_at/updated_at/updated_by`, `deleted_at`. Partial unique `WHERE is_default AND deleted_at IS NULL` (tepat satu default).
  - `org_subscriptions`: `id`, `org_id` (FK ON DELETE RESTRICT), `plan_id` (FK ON DELETE RESTRICT), `status` (`active|past_due|canceled`), `current_period_start/end` null, `started_at`, `created_at/updated_at`, `deleted_at`. Partial unique `WHERE deleted_at IS NULL` di `org_id` (satu sub aktif/org).
  - Seed: plan `regular` (`is_default=true`, `limits={"max_solutions":1,"max_capabilities_per_solution":3,"max_workspaces":1}`), `pro`, `enterprise` (limit lebih longgar/unlimited). Seed permission `manage:subscription_plan` untuk `platform_admin` (gaya seed 0004/0026, idempoten).
- [x] Modul `internal/modules/subscription/{model.go,repository.go,service.go,http.go}`:
  - `Service`: `CreatePlan/GetPlan/ListPlans/UpdatePlan/DeletePlan` (platform_admin), validasi whitelist key `limits`, jaga invariant single-default.
  - `EnsureDefault(ctx, orgID)` (port untuk organization), `GetOrgSubscription`, `ChangePlan(ctx, orgID, planID, actor)` (idempoten).
  - `Check(ctx, orgID, key, current)` → `nil` bila `current < limit` atau limit absen/unlimited; `CodePlanLimitExceeded` bila `current >= limit`.
- [x] Port + wiring: `SubscriptionInitializer` di `organization` (panggil di `Create`); `QuotaGuard` lokal di `ai_solution`/`ai_capability`/`workspace`/`dataset`/`deployment`, dipanggil sebelum create; semua dijembatani di `main.go`.
- [x] Enforcement pertama yang wajib lolos test: `ai_solution.Create` cek `max_solutions`; `ai_capability.Create` cek `max_capabilities_per_solution` (scope per solution).
- [x] `domerr.CodePlanLimitExceeded` + mapping 403 di `http_error.go`.
- [x] OpenAPI: tag `Subscriptions`, schema (`SubscriptionPlan`, `PlanLimits`, `OrgSubscription`, `PlanUpsert`, `ChangePlanRequest`), paths katalog `/subscription-plans` (CRUD, platform_admin) + `/organizations/{id}/subscription` (get + put change). `make openapi-lint` clean; `pnpm api:gen`.
- [x] FE: halaman super-admin katalog plan (Administration) — list/create/edit plan + editor `limits`; kartu subscription di setting org (plan saat ini + limit + pemakaian) + tombol Upgrade (delegasi ke payment P-191, disabled/"segera" bila belum ada).
- [x] Tests: unit service + HTTP; integrasi DB real (skip bila `AIFORGE_DB_DSN` kosong); migration 0037 up/down/up; test enforcement 1-solution/3-capability end-to-end (service level).

## Acceptance Criteria
- [x] Register user/org baru → otomatis punya `org_subscription` aktif di plan `regular` (default). (registrasi lewat `subscription.EnsureDefaultTx` di tx yang sama; admin org-create lewat port `EnsureDefault`.)
- [x] Plan `regular` (1 solution, 3 capability): create solution ke-2 → `403 PLAN_LIMIT_EXCEEDED`; create capability ke-4 dalam satu solution → `403 PLAN_LIMIT_EXCEEDED`. Resource existing tak terhapus saat limit diturunkan. (di-cover test `TestCreateEnforcesSolutionQuota`, `TestCreateEnforcesCapabilityQuota`, `TestLoweringLimitDoesNotDeleteButBlocksNext`.)
- [x] Hanya `platform_admin` yang bisa CRUD katalog plan (`manage:subscription_plan`); user biasa `403`. (route gated `RequirePermission(authz,"manage","subscription_plan",nil)`; permission di-seed hanya untuk `platform_admin`.)
- [x] Menurunkan/menaikkan `limits` sebuah plan langsung berlaku ke org yang subscribe (limit dibaca live). (`Check` resolve limit dari plan via `plan_id`, tanpa snapshot.)
- [x] `ChangePlan` mengubah plan org (limit ikut berubah); self-serve upgrade **tanpa** pembayaran tidak tersedia (endpoint `PUT /organizations/{id}/subscription` gated platform_admin; FE Upgrade disabled → delegasi P-191).
- [x] Tepat satu plan default dan satu subscription aktif per org — dijaga index DB (`idx_subscription_plans_one_default`, `idx_org_subscriptions_one_per_org`), bukan hanya aplikasi.

## Notes
Entitlement (jumlah resource) ≠ budget (pemakaian token/cost, P-145) — dua guard berbeda, jangan digabung.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| — | Planned | Slot P-190, grup billing baru (M16). Menunggu keputusan mulai bangun (mode SaaS, step monetization). |
| 2026-07-15 | DONE | **Control plane + OpenAPI + FE.** Migration `0037` (`subscription_plans` + `org_subscriptions`, partial-unique single-default & single-sub-per-org, seed `regular`/`pro`/`enterprise`, permission `manage:subscription_plan` untuk platform_admin saja — bukan org_admin, karena katalog platform-level). Modul `subscription/{model,repository,service,http}`: CRUD plan, `EnsureDefault`/`EnsureDefaultTx` (idempoten), `GetOrgSubscription` (lazy-ensure), `ChangePlan` (tolak plan inaktif), `Check` (fail-open kalau plan tak resolve; limit dibaca live; grandfather existing). `domerr.CodePlanLimitExceeded` → 403 di `http_error.go`. **Decoupling struktural** (pola P-148/P-145): tiap konsumen deklarasi `QuotaGuard`/`OrgResolver` lokal, dipenuhi `*subscription.Service` by method-shape; `subscription` tak impor konsumen dan sebaliknya; wiring di `main.go`. **Enforcement dipasang di `ai_solution.Create` (`max_solutions`, org-scoped via workspace→org), `ai_capability.Create` (`max_capabilities_per_solution`, per-solution, solution→workspace→org), dan `workspace.Create` (`max_workspaces`, org_id langsung)** — ketiga limit yang ada di seed `regular`. **Deviasi dari Task 3:** guard `dataset`/`deployment` belum dipasang (tak ada limit-nya di seed manapun; polanya identik, tinggal `SetQuotaGuard`+`CountByOrg` saat limit itu diperlukan). Registrasi self-serve pakai `EnsureDefaultTx` di dalam tx `ProvisionTx` (atomic: org+org_admin+workspace+subscription commit bareng); default-workspace registrasi lewat `CreateTx` jadi tak kena guard `max_workspaces` (workspace ke-2 lewat API baru diblok). OpenAPI: tag `Subscriptions` + 5 schema + envelope + 4 path; `pnpm api:gen` regen (`make openapi-lint` tak bisa dijalankan — Docker tak tersedia di WSL distro ini; YAML divalidasi via `python yaml.safe_load` + `openapi-typescript` sukses). FE: `features/subscription/subscription.ts`, `/plans` (katalog platform_admin: list/create/edit/delete + editor limits, kosong=unlimited) di grup System, `/subscription` (kartu plan org + entitlements + Upgrade disabled→P-191) di grup Operations; nav `CreditCard`. **Verified:** `go build`/`go vet`/`go test ./...` hijau repo-wide; web `tsc -b`/`vite build`/`eslint` (hanya 3 warning pre-existing)/`vitest` hijau (283 test, +8 `subscription.test.ts`). `make openapi-lint` **clean** (redocly, Docker tersedia). Migration 0037 **up/down/up hijau di Postgres nyata**; DB integration test `repository_test.go` **PASS** lawan Postgres (`TestRepoPlanAndSubscription`: seed default `regular`, flip single-default, auto-subscribe idempoten, one-sub-per-org index blokir insert kedua, ChangePlan, DeletePlan-refuse-while-subscribed). **API E2E live-driven** (server jalan, curl): register user baru → auto-subscribe `regular` (limits live `{max_solutions:1,max_capabilities_per_solution:3,max_workspaces:1}`); solution#2 → **403 PLAN_LIMIT_EXCEEDED**; capability#4 dalam satu solution → **403**; workspace#2 → **403**; org_admin PUT change-plan → **403 FORBIDDEN** (no self-serve upgrade); org_admin list catalog → **403** (platform_admin only); setelah grant platform_admin: list/PATCH catalog OK, naikkan `max_solutions` 1→2 → solution#2 **langsung 201** (limit live, no re-subscribe), ChangePlan org→`enterprise` (limits `{}` unlimited) → solution#3 **201**. **Belum:** dijalankan di browser (FE). Regular seed limit dipulihkan ke 1 setelah test. |
