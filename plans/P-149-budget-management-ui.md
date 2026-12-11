# P-149 — Budget & Cost Management UI

- Milestone: M11
- Status: Done
- Dependencies: P-145 (token/cost accounting + budgets, backend), P-146/P-147 (existing per-capability BudgetTab + OpenAPI), P-148 (secret management — sibling console pattern)
- Doc Ref: docs/future/05-generative-ai.md (budget), docs/future/08-other-ideas.md (P-184 broader ledger — this plan is the narrow FE+gap-fix slice, not the full ledger unification)
- Started: -
- Finished: -

## Goal
Consolidate scattered per-capability budget management (today: one `BudgetTab` instance duplicated on every generative capability's detail page, zero org-level UI, zero cross-capability view) into ONE central "Budgets" page — plus close 2 backend gaps recon surfaced: `GET /generative-budgets` returns every org's budgets with no scope filter and no RBAC check (cross-tenant read), and per-prediction token/cost is invisible in prediction history despite being recorded since migration 0031.

## Kondisi sekarang (recon 2026-07-13)
- Backend `budget` module (P-145, migration `0031`) is fully built: `generative_budgets` (scope `capability`|`org`, one live budget per scope target via partial unique index), `generative_spend` (durable per-period counter), `Check`/`Record` wired into the generative serving path (sync gate + async record), `CheckOrgSpend`/`RecordOrgCost` reused by fine-tuning (P-144).
- OpenAPI for it (`Generative Budgets` tag, 3 paths, 6 schemas) and FE (`BudgetTab.tsx`) were actually shipped by P-146/P-147, not P-145 — but neither `plans/P-145-token-cost-accounting.md`'s Status Log nor `CLAUDE.md`'s P-145 entry were updated to reflect that; both still say "Deferred: ... OpenAPI/FE". This plan's Status Log corrects that record.
- `web/src/pages/solutions/generative/BudgetTab.tsx` is mounted once per generative capability (`GenerativeSection.tsx`, embedded in both `GenerativeCapabilityDetailPage.tsx` and `CapabilityDetailPage.tsx`). It fetches **all** budgets via `GET /generative-budgets` and filters client-side for `scope==='capability' && capability_id===this one`. It can create/update/delete only that one capability's budget.
- **No FE ever creates an org-scoped budget** — the API supports `scope: 'org'`, but no form sends it. An org budget can only be set via raw API call today.
- **No aggregate view** — no way to see "which capabilities/orgs have budgets, how much they've spent this period" in one place.
- **Backend gap 1 (security)**: `budget.MountRoutes(r, budgetSvc)` is called in `main.go` without an `rbacSvc` argument, unlike `modeladapter`/`secretstore`/`finetune`/`rbac`/`audit`/`featureflag`. `ListBudgets` does a plain `SELECT ... ORDER BY created_at DESC` with **no `WHERE org_id = ...`, no scope check at all** — any authenticated user (any org) can list every org's budgets, capability ids, and USD/token limits.
- **Backend gap 2 (visibility)**: `prediction_history` has had `input_tokens`/`output_tokens`/`cost_usd` columns since migration `0031`, but `PredictionHistoryEvent` (OpenAPI) never got those fields, so the deployment detail's prediction history list shows no per-call cost — the only place cost is visible today is the aggregate `BudgetTab` spend cards and the fine-tune job list.
- Sidebar has no nav entry for budgets/cost at all (`web/src/components/layout/Sidebar.tsx`).

## Konsep target
```
Organization
  └── Budget (org-scoped, monthly, USD and/or token cap)
  └── AI Capability
         └── Budget (capability-scoped, monthly, USD and/or token cap)
```
One page, **`/budgets`** (Operations nav group, next to Monitoring/Deployments — cost is an operational concern), listing every budget the caller's org owns (org-scoped list, RBAC-gated), with:
- an **org budget** card (create/edit/delete the org's single budget, if any)
- a **capability budgets table** (every capability in the org that has a budget: name, scope, limit USD/tokens, this-period spend, status bar amber/red at 80%/100%, edit/delete) plus a "New capability budget" picker (choose an org capability that doesn't have one yet)
- each capability's own detail page (`GenerativeSection.tsx`) drops the full `BudgetTab` form and instead shows a small read-only summary card ("Budget: $42/$100 this period · 42%") + a "Manage in Budgets →" link to `/budgets` — single source of truth for editing.

## Scope
In:
- **Backend**: `budget.MountRoutes` gains an `authz httpserver.Authorizer` param + `manage:budget` permission (new migration, same seed shape as `manage:secrets`/`manage:model_adapter`), route-level org scoping via the existing `RequirePermission`+`orgScope` pattern; `ListBudgets` gains a required `org_id` (path) scope + repository `WHERE` clause (breaking change to the existing endpoint — acceptable, nothing in FE depends on the unscoped shape yet since `BudgetTab` already filters client-side and is being rewritten anyway).
- **Backend**: `PredictionHistoryEvent` OpenAPI schema + the Go type it's generated from gain `input_tokens`/`output_tokens`/`cost_usd` (already-stored columns, additive, no migration).
- **FE**: new `/budgets` page (Operations nav group) — org budget card, capability budgets table, create/edit/delete both scopes, spend visualization reusing `BudgetTab`'s progress-bar pattern.
- **FE**: `GenerativeSection.tsx`/`BudgetTab.tsx` replaced by a slim read-only summary + link; the create/edit/delete form logic moves to the new page (`features/budget/budget.ts` consolidates what's in `features/generative/generative.ts` today).
- **FE**: deployment detail's prediction history list gains a cost/tokens column when non-zero (generative predictions only; classic ML rows show `—`).
- OpenAPI regenerated (`pnpm api:gen`), `make openapi-lint`, tests (Go: RBAC gate + org-scoped list; FE: vitest for the new page + updated capability summary).

Out:
- The full P-184 cross-resource cost ledger (training minutes, storage, prediction count) — this plan stays inside the existing token/cost budget domain P-145 already built.
- Billing/invoicing.
- Per-workspace budgets (budgets stay capability- and org-scoped, matching the existing schema — no new scope level).
- Rate-limit/concurrency cap per deployment (P-145's own still-deferred item, unrelated to this UI consolidation).

## Desain teknis (rencana)
- **Migration**: add permission `manage:budget` (seed block identical to `0035`'s `manage:secrets` block) — no new tables, `generative_budgets`/`generative_spend` are unchanged.
- **`budget/http.go`**: `MountRoutes(r chi.Router, svc *Service, authz httpserver.Authorizer)` — mirrors `modeladapter`'s `orgScope`/`guard` pattern. Routes move from the flat `/generative-budgets` to `/organizations/{id}/generative-budgets(...)`, consistent with every other RBAC-gated module's URL shape (§6.3-safe: new prefix, no collision). Capability-scoped budget upserts still carry `capability_id` in the body; the org in the path is validated against the capability's resolved org (via the existing `OrgResolver`) the same way modeladapter validates cross-org pins.
- **`budget/service.go`**: `ListBudgets(ctx, orgID uuid.UUID) (...)` gains the org filter; capability-scoped budgets resolve to an org via the same `OrgResolver.OrgForCapability` the serving-path `Check` already uses (no new dependency).
- **`budget/repository.go`**: needs the capability→workspace→org chain since `generative_budgets.capability_id` doesn't carry `org_id` directly — `WHERE org_id = $1 OR capability_id IN (SELECT id FROM ai_capabilities WHERE workspace_id IN (SELECT id FROM workspaces WHERE organization_id = $1))` (or an equivalent join).
- **OpenAPI**: `Generative Budgets` paths move under `/organizations/{id}/generative-budgets(...)`; `PredictionHistoryEvent` schema gains 3 optional fields.
- **FE `features/budget/budget.ts`** (new, split out of `generative.ts`): types, `listBudgets(orgId)`, `upsertBudget`, `deleteBudget`, `getSpend(capabilityId)`, `formatUSD`/`formatTokens` (moved from `generative.ts`).
- **FE `pages/budgets/BudgetsPage.tsx`** (new): org card + `DataTable` of capability budgets, two dialogs (create org budget, create/edit capability budget — capability picker excludes ones that already have a budget), reuse `ConfirmDialog` for delete, reuse the amber/red progress-bar component extracted from `BudgetTab.tsx`.
- **FE capability detail**: `GenerativeSection.tsx`'s Budget tab content replaced by a `BudgetSummaryCard` (read-only, fetches this capability's own budget+spend, renders the same progress bar, links to `/budgets`).

## Fase kerja (rencana)
1. Backend: `manage:budget` permission migration + RBAC-gate `budget.MountRoutes` + move routes under `/organizations/{id}/...` + org-scoped `ListBudgets` + tests.
2. Backend: `PredictionHistoryEvent` cost/token fields (OpenAPI + Go response type) + tests.
3. OpenAPI regenerate + lint + `pnpm api:gen`.
4. FE: `features/budget/budget.ts` + `BudgetsPage.tsx` (org card + capability table + dialogs) + nav entry.
5. FE: replace `BudgetTab.tsx` usage in `GenerativeSection.tsx` with `BudgetSummaryCard` + link; delete the old form logic.
6. FE: prediction history cost/token column on deployment detail.
7. Tests (Go + vitest) + docs/Status Log.

## Keputusan (TERKUNCI 2026-07-13)
1. **Scope** → **FE + backend gap fixes**. Bukan cuma UI: RBAC-gate + org-scope `GET .../generative-budgets` (security gap), tambah form org-budget, tambah cost/token ke prediction history.
2. **Tab per-capability** → **dihapus, diganti summary + link**. Halaman `/budgets` jadi satu-satunya tempat create/edit/delete; capability detail cuma baca.
3. **Placement** → nav baru **"Budgets"** di grup **Operations**, path `/budgets`. Prediction-history cost visibility **masuk scope** plan ini juga (bukan plan terpisah).

## Acceptance Criteria (draft)
- [x] `GET .../generative-budgets` hanya kembalikan budget org milik caller (RBAC + org-scoped query); request tanpa `manage:budget` di org itu → 403.
- [x] Org admin bisa create/edit/delete budget **org-level** dari `/budgets` (sebelumnya cuma via raw API).
- [x] `/budgets` nampilin semua capability budget + spend dalam org dalam satu tabel, tanpa buka tiap capability satu-satu.
- [x] Capability detail page tidak lagi punya form budget — cuma ringkasan + link ke `/budgets`.
- [x] Prediction history di deployment detail nampilin token/cost per call utk prediksi generatif (kosong/dash utk classic ML).
- [x] Semua verifikasi (go build/vet/test, openapi-lint, web typecheck/lint/build/vitest) hijau.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-13 | Proposed → Planned | Recon: backend budget module (P-145) lengkap tapi `GET /generative-budgets` bocor lintas-org (tanpa RBAC/org-scope) — gap keamanan nyata, bukan hipotetis. FE budget UI sudah ada tapi scattered (satu `BudgetTab` per capability; P-146/P-147 yang benerin ship-nya, bukan P-145 — catatan status di `plans/P-145-token-cost-accounting.md` dan `CLAUDE.md` soal "OpenAPI/FE deferred" sudah stale, dikoreksi di sini). Org-scoped budget nol UI. Prediction-history cost invisible walau kolomnya sudah ada sejak migration 0031. Keputusan #1–#3 terkunci bareng user: scope FE+backend-gap-fix, tab per-capability dihapus diganti link, nav baru "Budgets" di Operations + prediction-history cost ikut masuk scope. Siap dieksekusi fase 1→7. Belum ada kode ditulis. |
| 2026-07-13 | Planned → Done | Fase 1: migration `0036` nambah permission `manage:budget` (grant shape sama seperti `manage:secrets`); `budget.MountRoutes` gains `authz httpserver.Authorizer`, routes pindah dari flat `/generative-budgets` ke `/organizations/{id}/generative-budgets(...)` (RBAC-gated via `RequirePermission` + org-scope resolver, pola sama seperti secretstore/modeladapter). `ListBudgets` sekarang wajib `orgID`; repository join lewat `capability_model_pins`→`model_adapters.org_id` (bukan lewat `ai_solutions`/`workspaces` seperti sketsa awal plan — lebih langsung, konsisten dengan `OrgResolver` yang udah dipakai `Check()`). `Service` gains `OrgOfBudget`/`OrgOfCapability` buat validasi cross-org di HTTP layer (404, gak leak row org lain) — upsert org-scope budget selalu pakai org dari path, bukan dari body (`org_id` dihapus total dari request body/schema). `http_test.go` baru: RBAC-deny 403, cross-org create/get/delete 404, list ke-scope per-org. Fase 2: `PredictionHistoryEvent` (OpenAPI) nambah `input_tokens`/`output_tokens`/`cost_usd` — ternyata Go struct (`HistoryEvent`) + handler udah nyimpen & nyerve field ini sejak P-145 (kolom migration 0031), murni gap dokumentasi OpenAPI, bukan gap kode. Fase 3: `openapi-lint` hijau; `pnpm api:gen` beres. Go `oapi-codegen` (`make openapi-codegen`) GAGAL tapi ini pre-existing & gak related — `internal/api/gen` gak pernah diimport/dipake modul manapun (handler semua hand-written), dan spec yang belum disentuh plan ini pun (`git stash` test) udah gagal duluan gara-gara `Connector.created_by` pake `type: [string, "null"]` yang gak dihandle `oapi-codegen@v2.4.1`. Dicatat sebagai known gap, gak diperbaiki (di luar scope P-149, modul `connector` gak disentuh). Fase 4–6 FE: `features/budget/budget.ts` baru (types + `listBudgets/upsertBudget/deleteBudget/getSpend` + `formatUSD/formatTokens` dipindah dari `generative.ts`); `/budgets` page (nav baru di Operations, icon `DollarSign`) — org budget card + capability budgets table (`DataTable`) + 2 dialog (org budget pakai path-org, capability budget pakai picker dari `GET /workspaces/{id}/generative-capabilities` filter yang belum punya budget); org-card spend didapat numpang dari respons spend salah satu capability (field `.org`) karena gak ada endpoint spend org-only tersendiri — pragmatic, sesuai API yang ada, gak nambah endpoint baru (di luar scope). `GenerativeSection.tsx`: tab "Budget" dihapus, diganti `BudgetSummaryCard` (read-only, selalu tampak di atas tabs, bukan disembunyikan di tab) + link "Manage in Budgets →"; `BudgetTab.tsx` dihapus. Deployment detail prediction-history table nambah kolom "Cost" (tokens+USD, dash `—` kalau classic ML/nol). Fase 7: Go build/vet/test hijau semua modul; web `tsc -b`+`vite build`/`eslint`/`vitest` hijau (275 test, +6 baru: 4 di `budget.test.ts`, 2 di `BudgetsPage.test.tsx`); 3 warning eslint pre-existing (shadcn fast-refresh, gak terkait). Belum didrive di browser terhadap backend live (pola yang sama seperti P-141–148 sebelumnya). |
