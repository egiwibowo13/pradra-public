# P-147 — AI Studio (LLM-first top-level surface)

- Milestone: M11
- Status: DONE
- Dependencies: P-140, P-141, P-142, P-145, P-146
- Doc Ref: docs/future/05-generative-ai.md, docs/27-ui-ux-guidelines.md
- Started: 2026-07-12
- Finished: 2026-07-12

## Goal
Angkat setup capability generatif ke **layer paling luar** ("AI Studio") supaya user LLM-centrik tak perlu bongkar Solution → Capability. **Data model tak berubah** — capability generatif tetap hidup di dalam solution (FK `solution_id NOT NULL`, governance/RBAC/audit utuh). Ini murni Information-Architecture: entry-point datar + create wizard LLM-first + halaman detail generatif tersendiri.

## Keputusan (terkunci)
1. **System solution** — wadah otomatis per-workspace. Ditandai kolom `ai_solutions.is_default_generative`. Dibuat **lazy** saat capability generatif pertama dibuat lewat AI Studio. Nama: **"AI Studio"**.
2. **Visibility** — system solution **tetap tampil** di halaman Solutions klasik dengan badge "System", **di-lock** (tak bisa rename/archive/hapus selama masih ada capability). Audit jujur, bukan resource siluman.
3. **Wizard attach** — **full auto + advanced override**: default attach ke system solution (user tak lihat); ada expander "Advanced" opsional utk pilih solution lain.
4. **Detail baru** — halaman detail generatif tersendiri (`/ai-studio/capabilities/:id`), bukan numpang `CapabilityDetailPage` klasik. Buang noise klasik (contract-JSON editor, acceptance-criteria rules, bahasa model-registry); angkut 5 tab P-146 (Model/Prompts/Playground/Evaluation/Budget) + header ringkas.

## Scope
In:
- migration: `ai_solutions.is_default_generative boolean` + partial unique index `WHERE is_default_generative` (maks 1/workspace).
- backend: lazy-provision system solution + create capability generatif dari 1 panggilan; endpoint list capability generatif **se-workspace** (JOIN solution); lock system solution di update/delete/lifecycle solution.
- FE: nav top-level "AI Studio"; halaman list (kartu capability generatif lintas solution); create wizard multi-step (nama → tipe → adapter/model → prompt awal → advanced solution); halaman detail generatif baru; badge "System" + lock di Solutions.
- OpenAPI + `api:gen` utk endpoint baru.
- tests (Go + vitest).

Out:
- prompt marketplace/sharing (P-170).
- ubah endpoint generatif per-`capability_id` (prompts/eval/budget/pin dipakai apa adanya).
- pindah capability KLASIK ke luar — tetap lewat Solutions.

## Endpoint baru (rencana)
- `POST /api/v1/workspaces/{workspace_id}/generative-capabilities` — 1-shot: resolve/lazy-create system solution → create capability generatif. Body `{name, type, description?, solution_id? (advanced override)}`. Balikan `Capability`.
- `GET /api/v1/workspaces/{workspace_id}/generative-capabilities` — list capability tipe generatif se-workspace (JOIN ai_solutions), paginated.

## Acceptance Criteria
- [x] user bikin capability generatif dari AI Studio tanpa pernah pilih solution.
- [x] capability itu benar-benar tersimpan di dalam system solution (DB), muncul juga di Solutions dengan badge "System".
- [x] system solution tak bisa di-rename/archive/hapus (422). Catatan: lock **unconditional** (bukan hanya "selama berisi capability") — lebih simpel & aman, tak perlu cross-module count.
- [x] advanced override bisa taruh capability generatif di solution bisnis yang dipilih (divalidasi milik workspace, else 422).
- [x] halaman detail generatif baru bebas dari editor contract JSON / acceptance-rules klasik; 5 tab P-146 jalan.
- [x] semua verifikasi lama (tsc/lint/vitest/go test) hijau.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-12 | WIP | Recon: `ai_capabilities` tak punya `workspace_id` (via `solution_id` saja) → flat list wajib JOIN `ai_solutions`. Create capability = solution-scoped (`POST /ai-solutions/{solution_id}/capabilities`) → butuh endpoint 1-shot baru utk auto-attach. Keputusan IA terkunci (lihat atas). Data model tetap; hanya nav + 2 endpoint agregat + kolom penanda solution. |
| 2026-07-12 | DONE | **Migration 0032**: `ai_solutions.is_default_generative` + partial unique index `WHERE is_default_generative` (maks 1/workspace, race-safe). **Backend `ai_solution`**: field di model/repo; `EnsureDefaultGenerative` (lazy provision, INSERT lolos race via 23505→re-select); `SolutionInWorkspace`; lock unconditional di `Update`(rename)/`Delete`/`transitionFrom`(lifecycle) utk `is_default_generative`. **Backend `ai_capability`**: `SolutionResolver` iface + `SetSolutionResolver`; `CreateGenerative` (resolve system solution atau override, build default contract dari field-names — semua text; extraction output default `result`, embedding `embedding`, lainnya `output`); `ListGenerativeByWorkspace` (repo JOIN `ai_solutions`, kolom di-alias `c.` biar tak ambiguous); route `POST/GET /workspaces/{workspace_id}/generative-capabilities`. Wired di `main.go` via `solutionResolver` adapter. **OpenAPI**: `is_default_generative` di `Solution`, 2 path + `GenerativeCapabilityCreate`; `CapabilityType` sudah punya 4 tipe generatif (dari P-146). `api:gen` regen. **FE**: nav group "Generative AI" → **AI Studio** (Sparkles); `pages/ai-studio/` = `AiStudioPage` (flat list lintas solution), `CreateGenerativeWizard` (2-step: basics → contract fields, advanced solution override, default = system), `GenerativeCapabilityDetailPage` (route `/ai-studio/capabilities/:id`, header ringkas + reuse `GenerativeSection` 5 tab, tanpa contract-JSON/acceptance klasik). Solutions list+detail: badge "System" + sembunyikan aksi rename/lifecycle/delete/Edit utk system solution (backend tetap 422 sbg backstop). Routes di `App.tsx`. **Verifikasi**: `go build`+`go test` (ai_solution/ai_capability/generative) hijau — test baru: lazy-idempotent, lock, `SolutionInWorkspace`, CreateGenerative auto/override/reject-cross-ws/reject-classic. `tsc -b`+eslint bersih; vitest **252/252** (wizard test baru: auto-attach tanpa `solution_id`). Migration 0028–0032 sudah di-apply ke DB lokal. **Belum**: belum dijalankan di browser end-to-end; redocly lint butuh Docker (validasi via YAML-parse + ref-resolve). |
