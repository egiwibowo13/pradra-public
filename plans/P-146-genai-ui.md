# P-146 — Generative AI UI

- Milestone: M11
- Status: DONE (knowledge-source sub-scope deferred — P-143 backend not built)
- Dependencies: P-141, P-142, P-143, P-145, P-100
- Doc Ref: docs/future/05-generative-ai.md, docs/27-ui-ux-guidelines.md
- Started: 2026-07-12
- Finished: 2026-07-12

## Goal
FE untuk capability generatif: konfigurasi adapter+prompt, playground, knowledge source, eval report generatif, budget.

## Scope
In:
- form capability generatif: pilih adapter/model (pinned), prompt editor + diff antar version, generation config
- playground uji prompt terhadap contoh input (bertanda draft, bukan production call)
- manajemen knowledge source + status ingest
- tampilan eval generatif: golden set score, judge score + rubric version, safety hit
- tampilan budget/token usage per capability
Out:
- prompt marketplace / sharing (P-170)

## Tasks
- [x] `pnpm api:gen` setelah kontrak API final (OpenAPI-first: gen/budget/adapter paths + schemas ditambah ke `openapi/aiforge.yaml`, `CapabilityType` enum diperlebar dg 4 tipe generatif, regen `web/src/api/schema.d.ts`)
- [x] pages + reuse komponen shared (DataTable/StatusBadge/ConfirmDialog/Tabs/Select/Switch)
- [x] prompt diff view
- [x] guard: deploy button hanya untuk version ter-evaluasi
- [x] tests vitest
- [x] backend: preview endpoint (dependency baru, lihat Status Log)

## Acceptance Criteria
- [x] user bisa buat → uji → evaluasi → deploy capability generatif tanpa menyentuh API manual
- [x] version belum dievaluasi tidak bisa dideploy dari UI (deploy men-cek eval-gate dulu; gate gagal → toast reason, activate tidak dipanggil; backend tetap 422 sebagai backstop)
- [x] badge status konsisten palet existing (reuse `StatusBadge`; skipped/insufficient neutral, bukan merah)

## Notes
Ikut aturan §6.8 + memory: token semantik shadcn/Tailwind, bukan hardcoded slate.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-12 | DONE | Recon menemukan 2 blocker: (1) **OpenAPI kosong** untuk endpoint generatif/budget/adapter — P-141/142/145 semua tinggalkan "OpenAPI/FE open", jadi `api:gen` tak menghasilkan tipe apa pun; (2) **tak ada endpoint preview draft** — playground butuh uji prompt version yang belum aktif, backend hanya punya production `POST /predict/{capability}` (versi aktif). Keputusan user: OpenAPI-first + tambah preview endpoint. **Backend:** `generative.Service.Preview` + `SetModelResolver` (`preview.go`), route `POST /capabilities/{id}/prompts/{version}/preview` — render versi mana pun (aktif/draft) lalu panggil pinned model; TIDAK ditulis ke prediction history, TIDAK kena budget, TIDAK lewat content filter (alat authoring, ditandai `draft:true`); reuse `validateExtraction`/`PrimaryOutputField`; embedding→Embed, extraction→Generate+validate (unparseable → raw text utk debugging, bukan 500), lainnya→Generate. Wired di `main.go` (`generativeSvc.SetModelResolver(modelAdapterSvc)`). Unit test `preview_test.go` (generation/active/reject-non-generative). **OpenAPI:** ~30 path + ~40 schema utk prompts/preview/diff, eval (golden-sets/config/runs/gate), budget+spend, model-adapters+pin; `CapabilityType` enum diperlebar dg `text_generation`/`summarization`/`extraction`/`embedding` (P-141 sudah perlebar DB CHECK tapi belum spec). Docker tak ada → `make openapi-lint` skip; divalidasi via parse YAML + cek semua `$ref` resolve. **FE:** `features/generative/generative.ts` (tipe+helper: `isGenerativeType`, metric readers, formatters); `pages/solutions/generative/` = `GenerativeSection` (Tabs) + `ModelPinTab` (registrasi adapter + pin/unpin, secret write-only), `PromptsTab` (list/add/deploy-with-gate/deactivate/diff), `PlaygroundTab` (preview draft), `EvaluationTab` (golden set + eval config/judge/content-filter + runs w/ named metrics), `BudgetTab` (budget + spend bar 80%/100% amber/merah). `CapabilityDetailPage` render `GenerativeSection` utk tipe generatif, `RetrainingSection` utk klasik. Semantic tokens, reuse shared components. **Verifikasi:** `tsc -b` + eslint bersih; vitest 251/251 lulus (2 suite baru: helper + deploy-guard). Go build + `go test ./internal/modules/generative/` lulus. **Deferred (P-143 belum dibangun):** UI knowledge source / ingest status — tak ada backend. **Belum:** OpenAPI belum di-lint via redocly (Docker absent); belum dijalankan di browser terhadap live provider (butuh adapter berkredensial); preview men-charge biaya provider nyata (rendah-volume, tak di-budget by design).
